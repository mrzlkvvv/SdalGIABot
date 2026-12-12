package logging

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDailyRotation(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.FixedZone("local", 7*3600))
	d := &daily{service: "bot", dir: t.TempDir(), now: func() time.Time { return now }}
	var stdout bytes.Buffer
	logger := jsonLogger("bot", io.MultiWriter(&stdout, d))
	logger.Info("before")
	now = now.Add(time.Second)
	logger.Info("after")
	if err := d.file.Close(); err != nil {
		t.Fatal(err)
	}
	var combined []byte
	for i, name := range []string{"bot-2026-12-31.log", "bot-2027-01-01.log"} {
		b, err := os.ReadFile(filepath.Join(d.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil || m["service"] != "bot" || m["msg"] != []string{"before", "after"}[i] {
			t.Fatal(m, err)
		}
		combined = append(combined, b...)
	}
	if !bytes.Equal(stdout.Bytes(), combined) {
		t.Fatal("stdout and daily files differ")
	}
}

func TestWeeklyArchiveAndRecovery(t *testing.T) {
	d := &daily{service: "bot", dir: t.TempDir()}
	path := func(name string) string { return filepath.Join(d.dir, name) }
	ctx := t.Context()
	now := time.Date(2026, 1, 12, 0, 0, 0, 0, time.FixedZone("local", 7*3600))
	old := []string{"bot-2025-12-29.log", "bot-2026-01-04.log"}
	keep := []string{"bot-2026-01-05.log", "bot-2026-01-11.log", "bot-2026-01-12.log", "updater-2025-12-30.log", "bot-bad.log"}
	for _, name := range append(keep, old...) {
		put(t, path(name), name)
	}
	archive := path("bot-2025-12-29.zip")
	put(t, archive+".tmp", "incomplete")
	if err := d.archive(ctx, now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("previous week archived too early", err)
	}
	if err := d.archive(ctx, now); err != nil {
		t.Fatal(err)
	}
	if err := d.verify(ctx, archive, "2025-12-29", nil, false); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = z.Close() }()
	if len(z.File) != 2 {
		t.Fatal(len(z.File))
	}
	for i, name := range old {
		if z.File[i].Name != name {
			t.Fatal(z.File[i].Name)
		}
		if _, err := os.Stat(path(name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(name, err)
		}
	}
	for _, name := range keep {
		if _, err := os.Stat(path(name)); err != nil {
			t.Fatal(err)
		}
	}
	// Имитируем остановку после удаления только первого файла.
	put(t, path(old[1]), old[1])
	if err := d.archive(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path(old[1])); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestCorruptOrMismatchedArchiveKeepsAllLogs(t *testing.T) {
	for _, kind := range []string{"crc", "missing", "changed", "foreign", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			d := &daily{dir: t.TempDir(), service: "updater"}
			names := []string{"updater-2026-01-01.log", "updater-2026-01-02.log"}
			for _, name := range names {
				put(t, filepath.Join(d.dir, name), "original")
			}
			var buf bytes.Buffer
			z := zip.NewWriter(&buf)
			entries := names
			switch kind {
			case "missing":
				entries = names[:1]
			case "foreign":
				entries = append(entries, "bot-2026-01-02.log")
			case "duplicate":
				entries = append(entries, names[0])
			}
			for i, name := range entries {
				w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
				if err != nil {
					t.Fatal(err)
				}
				content := "original"
				if i == 1 && kind == "changed" {
					content = "modified"
				}
				if _, err := io.WriteString(w, content); err != nil {
					t.Fatal(err)
				}
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			if kind == "crc" {
				buf.Bytes()[bytes.LastIndex(buf.Bytes(), []byte("original"))] ^= 1
			}
			archive := filepath.Join(d.dir, "updater-2025-12-29.zip")
			put(t, archive, buf.String())
			err := d.archive(t.Context(), time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))
			if err == nil || kind == "crc" && !errors.Is(err, zip.ErrChecksum) {
				t.Fatal(err)
			}
			for _, name := range names {
				if b, err := os.ReadFile(filepath.Join(d.dir, name)); err != nil || string(b) != "original" {
					t.Fatal(name, err)
				}
			}
		})
	}
}

func TestInterruptedCompression(t *testing.T) {
	d := &daily{service: "bot", dir: t.TempDir()}
	name := "bot-2026-01-01.log"
	put(t, filepath.Join(d.dir, name), "message")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.archiveWeek(ctx, "2025-12-29", []string{name}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := d.archiveWeek(t.Context(), "2025-12-29", []string{name}); err != nil {
		t.Fatal(err)
	}
}

func TestStartupAndIdleMidnight(t *testing.T) {
	t.Chdir(t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		if err := os.MkdirAll("data/logs", 0750); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		oldMonday := monday(now.AddDate(0, 0, -14))
		put(t, "data/logs/bot-"+oldMonday+".log", "old")
		_, stop, err := open("bot")
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		synctest.Wait()
		if _, err := os.Stat("data/logs/bot-" + oldMonday + ".zip"); err != nil {
			t.Fatal(err)
		}
		next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
		time.Sleep(time.Until(next))
		synctest.Wait()
		if _, err := os.Stat("data/logs/bot-" + next.Format(time.DateOnly) + ".log"); err != nil {
			t.Fatal(err)
		}
	})
}
