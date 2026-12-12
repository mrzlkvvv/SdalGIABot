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
- [ ] Complete logging for both services and verify weekly archives.
- [ ] Verify recovery, container builds, readiness and graceful shutdown with Compose.
- [ ] Show annual registration and deletion statistics to Telegram administrators.

## Документация

- [Спецификация](docs/SPEC.md)
- [Указания по реализации и критерии приёмки](docs/IMPLEMENTATION.md)
- [Agent working agreements](AGENTS.md)
