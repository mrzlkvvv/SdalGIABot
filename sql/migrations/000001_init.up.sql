CREATE TABLE users (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    external_id       BIGINT      NOT NULL,
    service           TEXT        NOT NULL,
    registered_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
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

    CHECK (
        CASE
            WHEN step IN ('class', 'complete', 'unsupported_region') THEN program IS NULL
            WHEN step IN ('region', 'last_name', 'first_name', 'subjects')
                THEN program IS NOT NULL AND program IN (9, 11)
            WHEN step IN ('patronymic', 'passport') THEN program IS NOT NULL AND program = 9
            WHEN step = 'registration_code' THEN program IS NOT NULL AND program = 11
            ELSE FALSE
        END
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
    score       BIGINT      NOT NULL CHECK (score BETWEEN 0 AND 4294967295),
    grade       SMALLINT,
    passed      BOOLEAN,
    received_at TIMESTAMPTZ NOT NULL,

    PRIMARY KEY (user_id, exam_type, year, subject),
    FOREIGN KEY (user_id, year, program)
        REFERENCES annual_programs (user_id, year, program) ON DELETE CASCADE,
    CHECK (btrim(subject) <> ''),
    CHECK (
        CASE exam_type
            WHEN 'oge' THEN program = 9 AND grade IS NOT NULL AND grade BETWEEN 2 AND 5 AND passed IS NULL
            WHEN 'ege' THEN program = 11 AND score <= 100 AND grade IS NULL AND passed IS NULL
            WHEN 'final_interview' THEN program = 9 AND grade IS NULL AND passed IS NOT NULL
            WHEN 'final_essay' THEN program = 11 AND grade IS NULL AND passed IS NOT NULL
            ELSE FALSE
        END
    )
);

CREATE INDEX results_annual_program_idx ON results (user_id, year, program);

CREATE TABLE result_jobs (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id UUID        NOT NULL UNIQUE REFERENCES subscriptions(id) ON DELETE CASCADE,
    available_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    claim_id        UUID,
    claimed_until   TIMESTAMPTZ,

    CHECK ((claim_id IS NULL) = (claimed_until IS NULL))
);

CREATE INDEX result_jobs_schedule_idx ON result_jobs (available_at);

CREATE TABLE outbox (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body          TEXT        NOT NULL,
    available_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    claim_id      UUID,
    claimed_until TIMESTAMPTZ,
    sent_at       TIMESTAMPTZ,

    CHECK ((claim_id IS NULL) = (claimed_until IS NULL)),
    CHECK (sent_at IS NULL OR claim_id IS NULL)
);

CREATE INDEX outbox_pending_idx ON outbox (available_at) WHERE sent_at IS NULL;
CREATE INDEX outbox_user_idx ON outbox (user_id);
