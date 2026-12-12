package logging

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func monday(t time.Time) string {
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format(time.DateOnly)
}

func (d *daily) week(name string) string {
	date, err := time.Parse(d.service+"-"+time.DateOnly+".log", name)
	if err != nil {
		return ""
	}
	return monday(date)
}

func (d *daily) archive(ctx context.Context, now time.Time) error {
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		return err
	}
	cutoff := monday(now.AddDate(0, 0, -7))
	weeks := make(map[string][]string)
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if week := d.week(entry.Name()); week != "" && week < cutoff {
			weeks[week] = append(weeks[week], entry.Name())
		}
	}
	var errs []error
	for week, names := range weeks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := d.archiveWeek(ctx, week, names); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", week, err))
		}
	}
	return errors.Join(errs...)
}

func (d *daily) archiveWeek(ctx context.Context, week string, names []string) error {
	path := filepath.Join(d.dir, d.service+"-"+week+".zip")
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		tmp := path + ".tmp"
		// После прерывания до публикации все исходники ещё на месте.
		if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := d.compress(ctx, tmp, names); err != nil {
			return err
		}
		if err := d.verify(ctx, tmp, week, names, true); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("invalid archive path %s", path)
	default:
		// После публикации часть проверенных исходников могла быть уже удалена.
		if err := d.verify(ctx, path, week, names, false); err != nil {
			return err
		}
	}
	dir, err := os.Open(d.dir)
	if err != nil {
		return err
	}
	if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
		return err
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(d.dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// Прерываем длительное сжатие и проверку при остановке сервиса.
type archiveReader struct {
	ctx context.Context
	src io.Reader
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func (d *daily) copyLog(ctx context.Context, dst io.Writer, name string) error {
	f, err := os.Open(filepath.Join(d.dir, name))
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, archiveReader{ctx, f})
	return errors.Join(err, f.Close())
}

func (d *daily) compress(ctx context.Context, path string, names []string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	for _, name := range names {
		dst, createErr := z.Create(name)
		if createErr != nil {
			err = createErr
			break
		}
		if err = d.copyLog(ctx, dst, name); err != nil {
			break
		}
	}
	return errors.Join(err, z.Close(), f.Sync(), f.Close())
}

func (d *daily) verify(ctx context.Context, path, week string, names []string, exact bool) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer func() { _ = z.Close() }()
	if exact && len(z.File) != len(names) {
		return errors.New("unexpected archive entry count")
	}
	sums := make(map[string][]byte)
	for _, entry := range z.File {
		if d.week(entry.Name) != week || sums[entry.Name] != nil {
			return fmt.Errorf("unexpected archive entry %q", entry.Name)
		}
		r, err := entry.Open()
		if err != nil {
			return err
		}
		// Читаем до EOF, чтобы archive/zip проверил размер и CRC.
		h := sha256.New()
		_, err = io.Copy(h, archiveReader{ctx, r})
		if err = errors.Join(err, r.Close()); err != nil {
			return err
		}
		sums[entry.Name] = h.Sum(nil)
	}
	for _, name := range names {
		h := sha256.New()
		if err := d.copyLog(ctx, h, name); err != nil {
			return err
		}
		if !bytes.Equal(h.Sum(nil), sums[name]) {
			return fmt.Errorf("archive does not match %s", name)
		}
	}
	return nil
}
