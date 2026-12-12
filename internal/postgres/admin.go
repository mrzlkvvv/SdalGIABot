package postgres

import "github.com/mrzlkvvv/SdalGIABot/internal/app"

const registrationYear = `EXTRACT(YEAR FROM u.registered_at AT TIME ZONE 'Asia/Novosibirsk')::integer = $1`

const annualAccounts = `
	SELECT u.id, u.profile_revision,
	       EXISTS (SELECT FROM results r WHERE r.user_id = u.id) AS has_results,
	       u.last_checked_at IS NOT NULL AND u.external_id <> ALL($2::bigint[]) AS checked_non_admin
	FROM users u
	WHERE u.service = 'telegram' AND ` + registrationYear

func (e eventTx) AnnualStats(year int, admins []int64) (app.AnnualStats, error) {
	s := app.AnnualStats{Year: year}
	err := e.tx.QueryRowxContext(e.ctx, `
		WITH accounts AS (`+annualAccounts+`)
		SELECT count(*), count(*) FILTER (WHERE has_results),
		       count(*) FILTER (WHERE checked_non_admin AND NOT has_results),
		       COALESCE((SELECT deleted FROM account_deletion_totals WHERE year = $1), 0)
		FROM accounts
	`, year, admins).Scan(&s.Registered, &s.WithResults, &s.Eligible, &s.Deleted)
	return s, err
}

const eligibleAccounts = `
	SELECT id, profile_revision FROM (` + annualAccounts + `) accounts
	WHERE checked_non_admin AND NOT has_results`

// Отпечаток учитывает замену аккаунта или изменение профиля даже при том же количестве.
const selectionHash = `sha256(convert_to(string_agg(id::text || ':' || profile_revision, ',' ORDER BY id), 'UTF8'))`

func (e eventTx) PrepareCleanup(year int, admins []int64) (string, int, error) {
	var token string
	var count int
	err := e.tx.QueryRowxContext(e.ctx, `
		WITH candidates AS (`+eligibleAccounts+`), saved AS (
			INSERT INTO admin_cleanup (admin_id, registration_year, selection_hash)
			SELECT $3, $1, `+selectionHash+` FROM candidates HAVING count(*) > 0
			ON CONFLICT (admin_id) DO UPDATE SET token = EXCLUDED.token,
			    registration_year = EXCLUDED.registration_year, selection_hash = EXCLUDED.selection_hash,
			    expires_at = EXCLUDED.expires_at
			RETURNING token
		)
		SELECT COALESCE((SELECT token::text FROM saved), ''), count(*) FROM candidates
	`, year, admins, e.accountID).Scan(&token, &count)
	return token, count, err
}

func (e eventTx) CancelCleanup(year int, token string) error {
	_, err := e.tx.ExecContext(e.ctx, `
		DELETE FROM admin_cleanup WHERE admin_id = $1 AND registration_year = $2 AND token::text = $3
	`, e.accountID, year, token)
	return err
}

func (e eventTx) ConfirmCleanup(year int, token string, admins []int64) (int, error) {
	// Блокируем аккаунты в одном порядке. Следующий запрос увидит результаты,
	// которые успел записать updater до получения блокировок.
	if _, err := e.tx.ExecContext(e.ctx, `
		SELECT u.id FROM users u JOIN (`+eligibleAccounts+`) candidates ON u.id = candidates.id
		WHERE EXISTS (SELECT FROM admin_cleanup WHERE admin_id = $3 AND registration_year = $1
		      AND token::text = $4 AND expires_at > clock_timestamp())
		ORDER BY u.id FOR UPDATE OF u
	`, year, admins, e.accountID, token); err != nil {
		return 0, err
	}
	var count int
	err := e.tx.GetContext(e.ctx, &count, `
		WITH confirmation AS (
			DELETE FROM admin_cleanup
			WHERE admin_id = $3 AND registration_year = $1 AND token::text = $4
			RETURNING selection_hash, expires_at
		), candidates AS (`+eligibleAccounts+`), verified AS (
			SELECT FROM confirmation WHERE expires_at > clock_timestamp()
			  AND selection_hash = (SELECT `+selectionHash+` FROM candidates)
		), removed AS (
			DELETE FROM users u USING candidates c WHERE u.id = c.id AND EXISTS (SELECT FROM verified)
			RETURNING u.id
		), totals AS (
			INSERT INTO account_deletion_totals (year, deleted)
			SELECT EXTRACT(YEAR FROM clock_timestamp() AT TIME ZONE 'Asia/Novosibirsk')::integer, count(*)
			FROM removed HAVING count(*) > 0
			ON CONFLICT (year) DO UPDATE SET deleted = account_deletion_totals.deleted + EXCLUDED.deleted
		)
		SELECT count(*) FROM removed
	`, year, admins, e.accountID, token)
	return count, err
}
