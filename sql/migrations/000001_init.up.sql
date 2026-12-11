CREATE TABLE users (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    external_id       BIGINT      NOT NULL,
    service           TEXT        NOT NULL,
    registered_at     TIMESTAMPTZ, -- Set once on completion.
    last_checked_at   TIMESTAMPTZ,
    profile_revision  BIGINT NOT NULL DEFAULT 0,
    deletion_token    UUID,
    first_name        TEXT,
    last_name         TEXT,
    patronymic        TEXT,
    passport_number   TEXT,
    registration_code TEXT,
    region_code       SMALLINT,
    program           SMALLINT CHECK (program IN (9, 11)),

    UNIQUE (service, external_id)
);

CREATE TABLE registrations (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    step    TEXT NOT NULL DEFAULT 'class',
    program SMALLINT,

    subject_draft TEXT[] NOT NULL DEFAULT '{}',
    confirmed_subjects TEXT[],
    subject_menu UUID,
    editing_subjects BOOLEAN NOT NULL DEFAULT FALSE,
    transfer_code TEXT,
    CHECK (step = 'subjects' OR
        (subject_draft = '{}' AND subject_menu IS NULL AND NOT editing_subjects)),
    CONSTRAINT registrations_step_check CHECK (
        CASE
            WHEN step IN ('class', 'complete', 'unsupported_region', 'profile', 'transfer_code',
                          'edit_last_name', 'edit_first_name', 'edit_patronymic', 'edit_passport',
                          'edit_registration_code', 'edit_region') THEN program IS NULL
            WHEN step IN ('region', 'last_name', 'first_name', 'subjects')
                THEN program IS NOT NULL AND program IN (9, 11)
            WHEN step IN ('patronymic', 'passport') THEN program IS NOT NULL AND program = 9
            WHEN step = 'registration_code' THEN program IS NOT NULL AND program = 11
            ELSE FALSE
        END
    ),
    CONSTRAINT registrations_transfer_code_check CHECK (
        transfer_code IS NULL OR (step = 'subjects' AND program = 11)
    )
);

CREATE TABLE inbound_events (
    user_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    event_id TEXT NOT NULL,

    PRIMARY KEY (user_id, event_id)
);

CREATE TABLE subscriptions (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    exam_type       TEXT        NOT NULL,
    subject         TEXT        NOT NULL,
    provider        TEXT        NOT NULL,
    region_code     SMALLINT    NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE (user_id, exam_type, subject),
    UNIQUE (id, user_id, provider),
    CHECK (exam_type IN ('oge', 'ege', 'final_interview', 'final_essay')),
    CHECK (btrim(subject) <> ''),
    -- Add a calendar year in UTC so local daylight-saving changes cannot shift expiry.
    CHECK (
        expires_at = (((created_at AT TIME ZONE 'UTC') + INTERVAL '1 year') AT TIME ZONE 'UTC')
    )
);

CREATE INDEX subscriptions_group_schedule_idx
    ON subscriptions (provider, exam_type, region_code, subject, next_attempt_at);

CREATE TABLE annual_programs (
    user_id UUID     NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    year    INTEGER  NOT NULL,
    program SMALLINT NOT NULL CHECK (program IN (9, 11)),

    PRIMARY KEY (user_id, year),
    UNIQUE (user_id, year, program)
);

CREATE TABLE results (
    user_id     UUID        NOT NULL,
    exam_type   TEXT        NOT NULL,
    year        INTEGER     NOT NULL,
    subject     TEXT        NOT NULL,
    program     SMALLINT    NOT NULL,
    provider_subject TEXT NOT NULL CHECK (btrim(provider_subject) <> ''),
    score       BIGINT      CHECK (score BETWEEN 0 AND 4294967295),
    grade       SMALLINT,
    passed      BOOLEAN,
    received_at TIMESTAMPTZ NOT NULL,

    PRIMARY KEY (user_id, year, exam_type, subject),
    FOREIGN KEY (user_id, year, program)
        REFERENCES annual_programs (user_id, year, program) ON DELETE CASCADE,
    CHECK (btrim(subject) <> ''),
    CONSTRAINT results_payload_check CHECK (
        CASE exam_type
            WHEN 'oge' THEN program = 9 AND score IS NOT NULL
                AND grade IS NOT NULL AND grade BETWEEN 2 AND 5 AND passed IS NULL
            WHEN 'ege' THEN program = 11 AND passed IS NULL
                AND (score IS NULL OR score <= 100)
                AND CASE
                    WHEN subject <> 'math_base' THEN grade IS NULL AND score IS NOT NULL
                    ELSE grade IS NOT NULL AND grade BETWEEN 2 AND 5
                END
            WHEN 'final_interview' THEN program = 9 AND score IS NOT NULL
                AND grade IS NULL AND passed IS NOT NULL
            WHEN 'final_essay' THEN program = 11 AND score IS NOT NULL
                AND grade IS NULL AND passed IS NOT NULL
            ELSE FALSE
        END
    )
);

CREATE TABLE result_notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    year INTEGER NOT NULL,
    -- Array of {exam_type, subject} keys in this report.
    result_keys JSONB NOT NULL CHECK (jsonb_typeof(result_keys) = 'array')
);
CREATE INDEX result_notifications_user_idx ON result_notifications (user_id);

CREATE TABLE result_jobs (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    subscription_id UUID UNIQUE,
    kind TEXT NOT NULL,
    registration_program SMALLINT,
    requires_subscription BOOLEAN NOT NULL DEFAULT FALSE,
    FOREIGN KEY (subscription_id, user_id, provider)
        REFERENCES subscriptions(id, user_id, provider) ON DELETE CASCADE,
    CHECK (
        (kind = 'registration' AND subscription_id IS NULL
            AND registration_program IS NOT NULL AND registration_program IN (9, 11))
        OR (kind IN ('probe', 'check') AND subscription_id IS NOT NULL
            AND registration_program IS NULL AND NOT requires_subscription)
    ),
    available_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    claim_id        UUID,
    claimed_until   TIMESTAMPTZ,

    CHECK ((claim_id IS NULL) = (claimed_until IS NULL))
);

CREATE UNIQUE INDEX result_jobs_registration_idx ON result_jobs (user_id)
    WHERE kind = 'registration';
CREATE INDEX result_jobs_provider_schedule_idx ON result_jobs (provider, available_at);
CREATE INDEX result_jobs_user_idx ON result_jobs (user_id);


CREATE TABLE outbox (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sequence_no   BIGINT GENERATED ALWAYS AS IDENTITY,
    keyboard      JSONB,
    edit_message_id INTEGER,
    subject_menu UUID,
    superseded BOOLEAN NOT NULL DEFAULT FALSE,
    body          TEXT        NOT NULL,
    available_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    claim_id      UUID,
    claimed_until TIMESTAMPTZ,
    sent_at       TIMESTAMPTZ,

    CHECK ((claim_id IS NULL) = (claimed_until IS NULL)),
    CHECK (sent_at IS NULL OR claim_id IS NULL)
);

CREATE INDEX outbox_pending_idx ON outbox (available_at, sequence_no)
    WHERE sent_at IS NULL AND NOT superseded;
CREATE INDEX outbox_user_idx ON outbox (user_id, sequence_no);

CREATE VIEW nimro_ready_users AS
SELECT id, program, profile_revision, region_code,
       first_name, last_name, patronymic, passport_number, registration_code
FROM users
WHERE registered_at IS NOT NULL AND region_code = 54 AND first_name IS NOT NULL AND last_name IS NOT NULL
  AND ((program = 9 AND passport_number IS NOT NULL)
       OR (program = 11 AND registration_code IS NOT NULL));

CREATE VIEW nimro_ready_subscriptions AS
SELECT s.* FROM subscriptions s JOIN nimro_ready_users u ON u.id = s.user_id
WHERE s.provider = 'nimro' AND s.expires_at > now() AND s.region_code = u.region_code
  AND ((u.program = 9 AND s.exam_type IN ('oge', 'final_interview'))
       OR (u.program = 11 AND s.exam_type IN ('ege', 'final_essay')));

CREATE TABLE account_deletion_totals (
    year    INTEGER PRIMARY KEY,
    deleted BIGINT NOT NULL CHECK (deleted > 0)
);
