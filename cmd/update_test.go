// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creativeprojects/go-selfupdate"
)

type fakeReleaseSource struct {
	releases []selfupdate.SourceRelease
	files    map[string][]byte
	err      error
}

func (s fakeReleaseSource) ListReleases(context.Context, selfupdate.Repository) ([]selfupdate.SourceRelease, error) {
	return s.releases, s.err
}

func (s fakeReleaseSource) DownloadReleaseAsset(_ context.Context, _ *selfupdate.Release, assetID int64) (io.ReadCloser, error) {
	for _, release := range s.releases {
		for _, asset := range release.GetAssets() {
			if data, ok := s.files[asset.GetName()]; ok && asset.GetID() == assetID {
				return io.NopCloser(bytes.NewReader(data)), nil
			}
		}
	}
	return nil, fmt.Errorf("fake source has no asset %d", assetID)
}

func fakeRelease(id int64, tag string, assetNames ...string) *selfupdate.HttpRelease {
	release := &selfupdate.HttpRelease{ID: id, TagName: tag}
	version := strings.TrimPrefix(tag, "v")
	for i, name := range assetNames {
		name = strings.NewReplacer("{tag}", tag, "{version}", version).Replace(name)
		release.Assets = append(release.Assets, &selfupdate.HttpAsset{
			ID:   id*100 + int64(i),
			Name: name,
			URL:  "https://example.invalid/" + tag + "/" + name,
		})
	}
	return release
}

var releaseAssetNames = []string{
	"mkbrr-gui_{tag}_darwin_universal.zip",
	"mkbrr-gui_{tag}_linux_amd64.tar.gz",
	"mkbrr-gui_{tag}_windows_amd64.zip",
	"mkbrr-gui_darwin_universal_{tag}.zip",
	"mkbrr-gui_linux_amd64_{tag}.tar.gz",
	"mkbrr-gui_windows_amd64_{tag}.zip",
	"mkbrr_{version}_checksums.txt",
	"mkbrr_{version}_darwin_arm64.tar.gz",
	"mkbrr_{version}_darwin_x86_64.tar.gz",
	"mkbrr_{version}_freebsd_x86_64.tar.gz",
	"mkbrr_{version}_linux_amd64.deb",
	"mkbrr_{version}_linux_arm.tar.gz",
	"mkbrr_{version}_linux_arm64.tar.gz",
	"mkbrr_{version}_linux_x86_64.tar.gz",
	"mkbrr_{version}_windows_x86_64.zip",
}

func TestCLIUpdaterPicksCLIArchive(t *testing.T) {
	source := fakeReleaseSource{releases: []selfupdate.SourceRelease{
		fakeRelease(2, "v1.29.0", releaseAssetNames...),
		fakeRelease(1, "v1.28.0", releaseAssetNames...),
	}}

	tests := []struct {
		os, arch string
		arm      uint8
		want     string
	}{
		{"linux", "amd64", 0, "mkbrr_1.29.0_linux_x86_64.tar.gz"},
		{"windows", "amd64", 0, "mkbrr_1.29.0_windows_x86_64.zip"},
		{"darwin", "amd64", 0, "mkbrr_1.29.0_darwin_x86_64.tar.gz"},
		{"darwin", "arm64", 0, "mkbrr_1.29.0_darwin_arm64.tar.gz"},
		{"linux", "arm64", 0, "mkbrr_1.29.0_linux_arm64.tar.gz"},
		{"linux", "arm", 6, "mkbrr_1.29.0_linux_arm.tar.gz"},
		{"freebsd", "amd64", 0, "mkbrr_1.29.0_freebsd_x86_64.tar.gz"},
	}
	for _, tt := range tests {
		t.Run(tt.os+"_"+tt.arch, func(t *testing.T) {
			updater, err := newCLIUpdater(selfupdate.Config{Source: source, OS: tt.os, Arch: tt.arch, Arm: tt.arm})
			if err != nil {
				t.Fatalf("newCLIUpdater: %v", err)
			}
			latest, found, err := updater.DetectLatest(t.Context(), selfupdate.ParseSlug("autobrr/mkbrr"))
			if err != nil || !found {
				t.Fatalf("DetectLatest: found=%v err=%v", found, err)
			}
			if latest.AssetName != tt.want {
				t.Errorf("asset = %q, want %q", latest.AssetName, tt.want)
			}
		})
	}
}

func TestCLIUpdaterReturnsSourceError(t *testing.T) {
	sourceErr := errors.New("rate limited")
	updater, err := newCLIUpdater(selfupdate.Config{Source: fakeReleaseSource{err: sourceErr}, OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("newCLIUpdater: %v", err)
	}
	if _, _, err := updater.DetectLatest(t.Context(), selfupdate.ParseSlug("autobrr/mkbrr")); !errors.Is(err, sourceErr) {
		t.Errorf("DetectLatest error = %v, want %v", err, sourceErr)
	}
}

func TestCLIUpdaterFindsChecksumsFile(t *testing.T) {
	source := fakeReleaseSource{releases: []selfupdate.SourceRelease{fakeRelease(1, "v1.29.0", releaseAssetNames...)}}
	updater, err := newCLIUpdater(selfupdate.Config{Source: source, OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("newCLIUpdater: %v", err)
	}
	latest, found, err := updater.DetectLatest(t.Context(), selfupdate.ParseSlug("autobrr/mkbrr"))
	if err != nil || !found {
		t.Fatalf("DetectLatest: found=%v err=%v", found, err)
	}
	if want := "https://example.invalid/v1.29.0/mkbrr_1.29.0_checksums.txt"; latest.ValidationAssetURL != want {
		t.Errorf("validation asset = %q, want %q", latest.ValidationAssetURL, want)
	}
}

func TestCLIUpdaterFailsWithoutChecksumsFile(t *testing.T) {
	var names []string
	for _, name := range releaseAssetNames {
		if !strings.HasSuffix(name, "_checksums.txt") {
			names = append(names, name)
		}
	}
	source := fakeReleaseSource{releases: []selfupdate.SourceRelease{fakeRelease(1, "v1.29.0", names...)}}
	updater, err := newCLIUpdater(selfupdate.Config{Source: source, OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("newCLIUpdater: %v", err)
	}
	if _, _, err := updater.DetectLatest(t.Context(), selfupdate.ParseSlug("autobrr/mkbrr")); !errors.Is(err, selfupdate.ErrValidationAssetNotFound) {
		t.Errorf("DetectLatest error = %v, want %v", err, selfupdate.ErrValidationAssetNotFound)
	}
}

func TestCLIUpdaterVerifiesChecksum(t *testing.T) {
	const archiveName = "mkbrr_1.29.0_linux_x86_64.tar.gz"
	archive := tarGzip(t, "mkbrr", []byte("new binary"))

	tests := []struct {
		name     string
		checksum [sha256.Size]byte
		wantErr  error
		want     string
	}{
		{"match", sha256.Sum256(archive), nil, "new binary"},
		{"mismatch", sha256.Sum256([]byte("tampered")), selfupdate.ErrChecksumValidationFailed, "old binary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := fakeReleaseSource{
				releases: []selfupdate.SourceRelease{fakeRelease(1, "v1.29.0", releaseAssetNames...)},
				files: map[string][]byte{
					archiveName:                  archive,
					"mkbrr_1.29.0_checksums.txt": fmt.Appendf(nil, "%x  %s\n", tt.checksum, archiveName),
				},
			}
			updater, err := newCLIUpdater(selfupdate.Config{Source: source, OS: "linux", Arch: "amd64"})
			if err != nil {
				t.Fatalf("newCLIUpdater: %v", err)
			}
			latest, found, err := updater.DetectLatest(t.Context(), selfupdate.ParseSlug("autobrr/mkbrr"))
			if err != nil || !found {
				t.Fatalf("DetectLatest: found=%v err=%v", found, err)
			}

			exe := filepath.Join(t.TempDir(), "mkbrr")
			if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
				t.Fatal(err)
			}
			err = updater.UpdateTo(t.Context(), latest, exe)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("UpdateTo error = %v, want %v", err, tt.wantErr)
			}
			got, err := os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("binary = %q, want %q", got, tt.want)
			}
		})
	}
}

func tarGzip(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
