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
- [ ] Verify recovery, container builds, readiness and graceful shutdown with Compose.
- [ ] Show annual registration and deletion statistics to Telegram administrators.

## Service logs

Both services emit JSON lines to stdout and `data/logs/<service>-YYYY-MM-DD.log` using server local time. At startup and midnight each service archives weeks older than the previous week. The date in `<service>-YYYY-MM-DD.zip` is the Monday of that week.

Bot logs include Telegram user IDs, full messages, captions and attachment metadata. They may contain passport numbers and registration codes. Restrict access to the log directory, container output and backups. Account deletion clears database records but does not erase existing logs or archives.

If verification fails, the service keeps the source logs and reports the error. Preserve the ZIP and original files before investigating. The next startup or midnight run retries verification and removes remaining sources only if they match the archive.

## Документация

- [Спецификация](docs/SPEC.md)
- [Указания по реализации и критерии приёмки](docs/IMPLEMENTATION.md)
- [Agent working agreements](AGENTS.md)
