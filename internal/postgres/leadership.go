package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
)

var _ app.ProviderLeadership = (*Store)(nil)

const providerLockNamespace = 0x7364616c

func (s *Store) WithProviderLeadership(ctx context.Context, provider string, run func(func(context.Context) error) error) (err error) {
	acquire, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := s.DB.Conn(acquire)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	var locked bool
	if err := conn.QueryRowContext(acquire, `SELECT pg_try_advisory_lock($1, hashtext($2))`, providerLockNamespace, provider).Scan(&locked); err != nil {
		discardProviderConnection(conn)
		return fmt.Errorf("acquire provider lock: %w", err)
	}
	if !locked {
		return nil
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		var unlocked bool
		unlockErr := conn.QueryRowContext(release, `SELECT pg_advisory_unlock($1, hashtext($2))`, providerLockNamespace, provider).Scan(&unlocked)
		if unlockErr != nil {
			discardProviderConnection(conn)
			err = errors.Join(err, fmt.Errorf("release provider lock: %w", unlockErr))
		} else if !unlocked {
			err = errors.Join(err, errors.New("provider lock was already lost"))
		}
	}()
	return run(conn.PingContext)
}

func discardProviderConnection(conn *sql.Conn) {
	// Соединение с возможной активной блокировкой нельзя вернуть в пул.
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
}
