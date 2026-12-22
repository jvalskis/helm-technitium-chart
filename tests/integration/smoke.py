"""One-member kind smoke check, executed inside the synthetic observer Pod."""

import os
from pathlib import Path
import socket
import struct
import sys
import uuid

sys.path.insert(0, "/scripts")
from managed_api import Deadline, TechnitiumClient


def read_exact(connection, size):
    result = bytearray()
    while len(result) < size:
        part = connection.recv(size - len(result))
        if not part:
            raise RuntimeError("truncated TCP DNS response")
        result.extend(part)
    return bytes(result)


def skip_name(message, position):
    while position < len(message):
        size = message[position]
        position += 1
        if size == 0:
            return position
        if size & 0xC0 == 0xC0:
            if position >= len(message):
                break
            return position + 1
        if size > 63 or position + size > len(message):
            break
        position += size
    raise RuntimeError("invalid DNS name")


def check_soa(address, zone, tcp, port=53):
    question = b"".join(bytes([len(label)]) + label.encode("ascii") for label in zone.split("."))
    message = struct.pack("!6H", 0xD150, 0, 1, 0, 0, 0) + question + b"\0" + struct.pack("!2H", 6, 1)
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM if tcp else socket.SOCK_DGRAM) as connection:
        connection.settimeout(5)
        connection.connect((address, port))
        if tcp:
            connection.sendall(struct.pack("!H", len(message)) + message)
            response = read_exact(connection, struct.unpack("!H", read_exact(connection, 2))[0])
        else:
            connection.send(message)
            response = connection.recv(65535)
    if len(response) < 12:
        raise RuntimeError("short DNS response")
    identifier, flags, questions, answers, _, _ = struct.unpack("!6H", response[:12])
    if (identifier != 0xD150 or not flags & 0x8000 or not flags & 0x0400
            or flags & 0x020F or questions != 1 or answers < 1):
        raise RuntimeError("DNS did not return an authoritative, successful SOA answer")
    position = skip_name(response, 12) + 4
    for _ in range(answers):
        position = skip_name(response, position)
        if position + 10 > len(response):
            break
        record_type, record_class, _, size = struct.unpack_from("!2HIH", response, position)
        position += 10
        if position + size > len(response):
            break
        if record_type == 6 and record_class == 1 and size >= 22:
            return
        position += size
    raise RuntimeError("DNS response contains no complete SOA record")


def main():
    if os.environ["NAMESPACE"] != "technitium-smoke" or os.environ["SECONDARIES"] != "0":
        raise RuntimeError("this smoke check requires the disposable one-member fixture")
    base, domain = os.environ["MEMBER_BASE"], os.environ["CLUSTER_DOMAIN"]
    fullname = base.removesuffix("-cluster")
    expected = f"{base}-0.{domain}"
    credential = Path(os.environ["PASSWORD_FILE"]).read_text()
    if credential != "synthetic-chart-test-only":
        raise RuntimeError("this smoke check requires the synthetic chart credentials")
    deadline = Deadline(60)
    client = TechnitiumClient(
        socket.gethostbyname(f"{fullname}-web"), os.environ["HTTPS_PORT"],
        os.environ["OBSERVER_USER"], credential,
        verify_tls=os.environ["VERIFY_TLS"] == "true", server_name=expected,
    )
    state = deadline.retry(lambda: client.state(deadline))
    peer_ip = socket.gethostbyname(f"{base}-0-web")
    if (not state.initialized or state.name != expected or state.domain != domain
            or set(state.members) != {expected} or state.primary.name != expected
            or peer_ip not in state.primary.addresses):
        raise RuntimeError("the primary Service did not reach the initialized one-member cluster")
    zone = f"chart-smoke-{uuid.uuid4().hex[:8]}.example.test"
    client.call("/api/zones/create", deadline, form={"zone": zone, "type": "Primary"})
    try:
        dns_ip = socket.gethostbyname(f"{fullname}-dns")
        check_soa(dns_ip, zone, tcp=False)
        check_soa(dns_ip, zone, tcp=True)
    finally:
        client.call("/api/zones/delete", deadline, form={"zone": zone})
    print("One-member initialization, primary routing and UDP/TCP DNS checks passed.", flush=True)


if __name__ == "__main__":
    main()
