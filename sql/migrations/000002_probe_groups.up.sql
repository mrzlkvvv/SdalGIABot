CREATE TABLE probe_groups (
    provider      TEXT        NOT NULL,
    exam_type     TEXT        NOT NULL,
    region_code   SMALLINT    NOT NULL,
    subject       TEXT        NOT NULL,
    next_probe_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (provider, exam_type, region_code, subject)
);

CREATE INDEX probe_groups_schedule_idx ON probe_groups (provider, next_probe_at);
