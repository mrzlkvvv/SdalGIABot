CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE users (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    external_id BIGINT      NOT NULL,
    service     VARCHAR(8)  NOT NULL,
    first_name  VARCHAR(64) NOT NULL,
    last_name   VARCHAR(64) NOT NULL,
    patronymic  VARCHAR(64),

    CONSTRAINT unique_user_service UNIQUE (external_id, service)
);

CREATE TABLE subscriptions (
    user_id           UUID        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    exam_type         VARCHAR(3)  NOT NULL,
    subjects          TEXT[]      NOT NULL,
    results_provider  VARCHAR(16) NOT NULL,
    passport_number   VARCHAR(16),
    region_code       SMALLINT    NOT NULL,
    registration_code VARCHAR(14),
    created_at        TIMESTAMP   NOT NULL DEFAULT NOW()
);

CREATE TABLE results (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    subject    VARCHAR(64) NOT NULL,
    score      SMALLINT,
    mark       VARCHAR(5)  NOT NULL,
    fetched_at TIMESTAMP   NOT NULL DEFAULT NOW(),

    PRIMARY KEY (user_id, subject)
);
