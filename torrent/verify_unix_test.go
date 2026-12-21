// Copyright (c) 2025-2026, s0up4200 <s0up4200@pm.me> and the mkbrr contributors.
// SPDX-License-Identifier: GPL-2.0-or-later

//go:build !windows

package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerifyData_ManyFilesUnderOpenFileLimit(t *testing.T) {
	const numFiles = 600
	const fileLimit = 256

	tempDir := t.TempDir()
	contentDir := filepath.Join(tempDir, "content")
	require.NoError(t, os.Mkdir(contentDir, 0o755))
	data := make([]byte, 1000)
	for i := 0; i < numFiles; i++ {
		for j := range data {
			data[j] = byte(i + j)
		}
		require.NoError(t, os.WriteFile(filepath.Join(contentDir, fmt.Sprintf("f%04d.bin", i)), data, 0o644))
	}

	pieceLenExp := uint(15)
	torrentPath := filepath.Join(tempDir, "many.torrent")
	_, err := Create(CreateOptions{
		Path:           contentDir,
		OutputPath:     torrentPath,
		PieceLengthExp: &pieceLenExp,
		NoCreator:      true,
		NoDate:         true,
		Quiet:          true,
	})
	require.NoError(t, err)

	var orig syscall.Rlimit
	require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_NOFILE, &orig))
	if orig.Cur < fileLimit {
		t.Skipf("open file limit %d is below %d", orig.Cur, fileLimit)
	}
	lowered := orig
	lowered.Cur = fileLimit
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_NOFILE, &lowered))
	t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &orig) })

	result, err := VerifyData(VerifyOptions{
		TorrentPath: torrentPath,
		ContentPath: contentDir,
		Quiet:       true,
		Workers:     1,
	})
	require.NoError(t, err)
	require.Zero(t, result.BadPieces)
	require.InDelta(t, 100.0, result.Completion, 0.001)
}
