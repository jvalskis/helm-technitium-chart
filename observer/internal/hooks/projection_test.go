// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDirectoryProjectionExposesRenewalTimestamp(t *testing.T) {
	// Simulate kubelet's atomic ..data swap with dummy data. The server reads
	// lstat on the final component; mounting its parent leaves that component a
	// symlink with an unchanged timestamp, so mount the grandparent instead.
	root := t.TempDir()
	for i, revision := range []string{"v1", "v2"} {
		if err := os.MkdirAll(filepath.Join(root, revision, "server"), 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"keystore.p12", "server/keystore.p12"} {
			path := filepath.Join(root, revision, name)
			if err := os.WriteFile(path, []byte(revision), 0600); err != nil {
				t.Fatal(err)
			}
			mtime := time.Unix(int64((i+1)*100), 0)
			if err := os.Chtimes(path, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, target := range map[string]string{"..data": "v1", "keystore.p12": "..data/keystore.p12", "server": "..data/server"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	flat, nested := filepath.Join(root, "keystore.p12"), filepath.Join(root, "server/keystore.p12")
	before, err := os.Lstat(flat)
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.Lstat(nested)
	if err != nil || first.ModTime().Unix() != 100 {
		t.Fatal("initial projected timestamp is wrong")
	}
	if err := os.Symlink("v2", filepath.Join(root, "..data_tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "..data_tmp"), filepath.Join(root, "..data")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{flat, nested} {
		content, err := os.ReadFile(path)
		if err != nil || string(content) != "v2" {
			t.Fatal("projected content did not rotate")
		}
	}
	after, err := os.Lstat(flat)
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("flat symlink timestamp changed unexpectedly")
	}
	file, err := os.Lstat(nested)
	if err != nil || !file.Mode().IsRegular() || file.ModTime().Unix() != 200 {
		t.Fatal("nested projected file did not expose the new regular-file timestamp")
	}
}
