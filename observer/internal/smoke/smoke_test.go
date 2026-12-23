// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package smoke

import (
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func response(t *testing.T) dnsmessage.Message {
	t.Helper()
	name, err := dnsmessage.NewName("smoke.example.test.")
	if err != nil {
		t.Fatal(err)
	}
	return dnsmessage.Message{Header: dnsmessage.Header{ID: 0xD150, Response: true, Authoritative: true}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeSOA, Class: dnsmessage.ClassINET}}, Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, TTL: 300}, Body: &dnsmessage.SOAResource{NS: name, MBox: name, Serial: 1, Refresh: 300, Retry: 60, Expire: 3600, MinTTL: 300}}}}
}

func TestAuthoritativeSOAValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*dnsmessage.Message)
		valid  bool
	}{
		{"valid", func(m *dnsmessage.Message) {}, true},
		{"wrong ID", func(m *dnsmessage.Message) { m.ID++ }, false},
		{"not a response", func(m *dnsmessage.Message) { m.Response = false }, false},
		{"not authoritative", func(m *dnsmessage.Message) { m.Authoritative = false }, false},
		{"truncated", func(m *dnsmessage.Message) { m.Truncated = true }, false},
		{"NXDOMAIN", func(m *dnsmessage.Message) { m.RCode = dnsmessage.RCodeNameError }, false},
		{"missing question", func(m *dnsmessage.Message) { m.Questions = nil }, false},
		{"wrong question", func(m *dnsmessage.Message) { m.Questions[0].Type = dnsmessage.TypeA }, false},
		{"wrong class", func(m *dnsmessage.Message) { m.Answers[0].Header.Class = dnsmessage.ClassCHAOS }, false},
		{"wrong owner", func(m *dnsmessage.Message) {
			m.Answers[0].Header.Name = dnsmessage.MustNewName("other.example.test.")
		}, false},
		{"mixed-case owner", func(m *dnsmessage.Message) {
			m.Answers[0].Header.Name = dnsmessage.MustNewName("Smoke.Example.TEST.")
		}, true},
		{"missing answer", func(m *dnsmessage.Message) { m.Answers = nil }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := response(t)
			test.change(&m)
			data, err := m.Pack()
			if err != nil {
				t.Fatal(err)
			}
			if got := validateSOA(data, "smoke.example.test"); (got == nil) != test.valid {
				t.Fatalf("DNS validation = %v", got)
			}
		})
	}
	for _, data := range [][]byte{{}, {0, 1}, {0, 1, 2, 3}, make([]byte, 12)} {
		if err := validateSOA(data, "smoke.example.test"); err == nil {
			t.Fatal("malformed DNS response accepted")
		}
	}
}

func TestUDPAndTCPWireChecks(t *testing.T) {
	m := response(t)
	data, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	for _, network := range []string{"udp", "tcp"} {
		t.Run(network, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if network == "udp" {
				server, err := net.ListenPacket("udp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer server.Close()
				go func() {
					query := make([]byte, 512)
					_, address, err := server.ReadFrom(query)
					if err == nil {
						_, _ = server.WriteTo(data, address)
					}
				}()
				if err := checkSOA(ctx, server.LocalAddr().String(), "smoke.example.test", network); err != nil {
					t.Fatal(err)
				}
			} else {
				server, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer server.Close()
				go func() {
					connection, err := server.Accept()
					if err != nil {
						return
					}
					defer connection.Close()
					var size [2]byte
					if _, err := io.ReadFull(connection, size[:]); err != nil {
						return
					}
					query := make([]byte, binary.BigEndian.Uint16(size[:]))
					if _, err := io.ReadFull(connection, query); err != nil {
						return
					}
					frame := append(binary.BigEndian.AppendUint16(nil, uint16(len(data))), data...)
					for _, b := range frame {
						if _, err := connection.Write([]byte{b}); err != nil {
							return
						}
					}
				}()
				if err := checkSOA(ctx, server.Addr().String(), "smoke.example.test", network); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestProductionInputsRejectedBeforeNetworkAccess(t *testing.T) {
	err := Run(context.Background(), func(string) string { return "production" }, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err == nil {
		t.Fatal("smoke check accepted a production namespace")
	}
}
