# SdalGIABot

Telegram-бот сообщает школьникам о появлении результатов ГИА. Первый релиз работает с НИМРО для Новосибирской области. После регистрации ученик видит последние результаты, может открыть историю за прошлые годы и изменить предметы или данные профиля.

## TODO

- [x] Set up the Go module, bot and updater entry points, application interfaces and PostgreSQL schema.
- [x] Apply migrations at startup and implement storage with sqlx.
- [x] Register students in private chats, select subjects and schedule the first check.
- [x] Integrate NIMRO, run sample and bulk checks, store results and deliver notifications.
- [x] Show the home screen, check status, subject list and yearly results. Support switching from OGE to EGE.
- [x] Edit subject subscriptions after registration.
- [x] Edit and clear profile fields, pause checks for incomplete profiles and resume them when eligible.
- [x] Allow users to delete their account with confirmation during and after registration.
- [x] Complete logging for both services and verify weekly archives.
- [x] Verify recovery, container builds, readiness and graceful shutdown with Compose.
- [x] Show annual Telegram statistics and support confirmed cleanup of accounts without results.

## Telegram administration

Set `TELEGRAM_ADMIN_IDS` in `config/bot.env` to a comma-separated list of positive Telegram user IDs. Recreate the bot container after changing the list. An empty list disables administration. Administrators can open «📊 Статистика» in a private chat from the initial class selection screen or the main keyboard.

The selected year groups existing accounts by completed registration date in Novosibirsk. A single saved result from any year counts as having results. Deletions are counted separately by deletion year.

«Удалить без результатов» only includes non-admin accounts with a successful check of the current profile and no stored results. An empty response can also mean results are still pending. Review the count before confirming. Confirmation is single-use, expires after one minute and fails if the selection or profile revisions change. Deletion also removes subscriptions and queued messages.

## Compose recovery

Compose restarts `bot` and `updater` on a nonzero exit. A failed readiness probe alone does not restart a running container. After a database outage, check both services with `docker compose -f deploy/compose.yml ps`. If a service keeps restarting, inspect its logs and database configuration.

Use `docker compose -f deploy/compose.yml stop` for a planned shutdown. The bot has 25 seconds to stop and the updater has 35 seconds. After a crash, unfinished checks and messages become eligible again when their leases expire. Telegram may receive a message twice if it accepted the first send before the bot recorded delivery.

## Service logs

Both services emit JSON lines to stdout and `data/logs/<service>-YYYY-MM-DD.log` using server local time. At startup and midnight each service archives weeks older than the previous week. The date in `<service>-YYYY-MM-DD.zip` is the Monday of that week.

Bot logs include Telegram user IDs, full messages, captions and attachment metadata. They may contain passport numbers and registration codes. Restrict access to the log directory, container output and backups. Account deletion clears database records but does not erase existing logs or archives.

If verification fails, the service keeps the source logs and reports the error. Preserve the ZIP and original files before investigating. The next startup or midnight run retries verification and removes remaining sources only if they match the archive.

## Документация

- [Спецификация](docs/SPEC.md)
- [Указания по реализации и критерии приёмки](docs/IMPLEMENTATION.md)
- [Agent working agreements](AGENTS.md)
