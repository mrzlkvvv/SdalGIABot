use crate::{
    application::{
        AccountId,
        registration::{Handling, RegistrationStore},
    },
    domain::{
        Program,
        registration::{Answer, Step},
    },
};
use sqlx::{PgConnection, PgPool, types::Uuid};

pub struct PostgresRegistration(pub PgPool);

fn number(p: Program) -> i16 {
    match p {
        Program::GradeNine => 9,
        Program::GradeEleven => 11,
    }
}

fn encode(step: Step) -> (&'static str, Option<i16>) {
    match step {
        Step::Class => ("class", None),
        Step::Region(p) => ("region", Some(number(p))),
        Step::LastName(p) => ("last_name", Some(number(p))),
        Step::FirstName(p) => ("first_name", Some(number(p))),
        Step::Patronymic => ("patronymic", Some(9)),
        Step::Passport => ("passport", Some(9)),
        Step::RegistrationCode => ("registration_code", Some(11)),
        Step::Subjects(p) => ("subjects", Some(number(p))),
        Step::Complete => ("complete", None),
        Step::UnsupportedRegion => ("unsupported_region", None),
    }
}

fn decode(name: &str, program: Option<i16>) -> Result<Step, sqlx::Error> {
    use Program::*;
    let steps = [
        Step::Class,
        Step::Region(GradeNine),
        Step::Region(GradeEleven),
        Step::LastName(GradeNine),
        Step::LastName(GradeEleven),
        Step::FirstName(GradeNine),
        Step::FirstName(GradeEleven),
        Step::Patronymic,
        Step::Passport,
        Step::RegistrationCode,
        Step::Subjects(GradeNine),
        Step::Subjects(GradeEleven),
        Step::Complete,
        Step::UnsupportedRegion,
    ];
    steps
        .into_iter()
        .find(|step| encode(*step) == (name, program))
        .ok_or_else(|| sqlx::Error::Protocol("Invalid registration state".into()))
}

fn prompt(step: Step) -> &'static str {
    match step {
        Step::Class => {
            "Пока доступны результаты НИМРО для Новосибирской области. Выберите класс: 9 или 11."
        }
        Step::Region(_) => "Укажите ваш регион.",
        Step::LastName(_) => "Введите фамилию.",
        Step::FirstName(_) => "Введите имя.",
        Step::Patronymic => "Введите отчество или пропустите этот шаг.",
        Step::Passport => "Введите номер паспорта без серии.",
        Step::RegistrationCode => "Введите код регистрации из уведомления.",
        Step::Subjects(_) => "Выберите сдаваемые предметы.",
        Step::Complete => "Регистрация завершена.",
        Step::UnsupportedRegion => "Пока доступны только результаты Новосибирской области.",
    }
}

async fn save_answer(
    db: &mut PgConnection,
    id: Uuid,
    step: Step,
    answer: &Answer<'_>,
) -> Result<(), sqlx::Error> {
    const NOVOSIBIRSK: i16 = 54;
    match (step, answer) {
        (Step::Class, Answer::Class(p)) => {
            sqlx::query("UPDATE users SET program=$2 WHERE id=$1")
                .bind(id)
                .bind(number(*p))
                .execute(db)
                .await?;
        }
        (Step::Region(_), Answer::Region { novosibirsk }) => {
            sqlx::query("UPDATE users SET region_code=$2 WHERE id=$1")
                .bind(id)
                .bind(novosibirsk.then_some(NOVOSIBIRSK))
                .execute(db)
                .await?;
        }
        (Step::Subjects(program), Answer::Subjects(subjects)) => {
            let exam = match program {
                Program::GradeNine => "oge",
                Program::GradeEleven => "ege",
            };
            sqlx::query("INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, expires_at)
                SELECT id, $2, subject, 'nimro', region_code, ((now() AT TIME ZONE 'UTC') + interval '1 year') AT TIME ZONE 'UTC'
                FROM users CROSS JOIN unnest($3::text[]) AS subjects(subject) WHERE id=$1
                ON CONFLICT (user_id, exam_type, subject) DO NOTHING")
                .bind(id).bind(exam).bind(*subjects).execute(db).await?;
        }
        _ => {
            let statement = match step {
                Step::LastName(_) => "UPDATE users SET last_name=$2 WHERE id=$1",
                Step::FirstName(_) => "UPDATE users SET first_name=$2 WHERE id=$1",
                Step::Patronymic => "UPDATE users SET patronymic=$2 WHERE id=$1",
                Step::Passport => "UPDATE users SET passport_number=$2 WHERE id=$1",
                Step::RegistrationCode => "UPDATE users SET registration_code=$2 WHERE id=$1",
                _ => return Err(sqlx::Error::Protocol("Invalid accepted answer".into())),
            };
            let value = match answer {
                Answer::Text(value) => Some(*value),
                Answer::Skip => None,
                _ => return Err(sqlx::Error::Protocol("Invalid field value".into())),
            };
            sqlx::query(statement)
                .bind(id)
                .bind(value)
                .execute(db)
                .await?;
        }
    }
    Ok(())
}

impl RegistrationStore for PostgresRegistration {
    type Error = sqlx::Error;
    async fn apply_once(
        &mut self,
        account: AccountId,
        event: &str,
        answer: &Answer<'_>,
        transition: impl FnOnce(Step) -> Handling + Send,
    ) -> Result<Handling, Self::Error> {
        let id = Uuid::from_u128(account.0);
        let mut tx = self.0.begin().await?;
        sqlx::query("SELECT id FROM users WHERE id=$1 FOR UPDATE")
            .bind(id)
            .fetch_one(&mut *tx)
            .await?;
        let inserted = sqlx::query(
            "INSERT INTO inbound_events (user_id,event_id) VALUES ($1,$2) ON CONFLICT DO NOTHING",
        )
        .bind(id)
        .bind(event)
        .execute(&mut *tx)
        .await?;
        if inserted.rows_affected() == 0 {
            tx.commit().await?;
            return Ok(Handling::Duplicate);
        }
        sqlx::query("INSERT INTO registrations (user_id) VALUES ($1) ON CONFLICT DO NOTHING")
            .bind(id)
            .execute(&mut *tx)
            .await?;
        let (name, program): (String, Option<i16>) =
            sqlx::query_as("SELECT step,program FROM registrations WHERE user_id=$1 FOR UPDATE")
                .bind(id)
                .fetch_one(&mut *tx)
                .await?;
        let step = decode(&name, program)?;
        let outcome = transition(step);
        let reply = match outcome {
            Handling::Applied(next) => {
                save_answer(&mut tx, id, step, answer).await?;
                let (name, program) = encode(next);
                sqlx::query("UPDATE registrations SET step=$2, program=$3 WHERE user_id=$1")
                    .bind(id)
                    .bind(name)
                    .bind(program)
                    .execute(&mut *tx)
                    .await?;
                prompt(next).to_owned()
            }
            Handling::Invalid(current) => format!("Ответ не принят. {}", prompt(current)),
            Handling::Duplicate => {
                return Err(sqlx::Error::Protocol(
                    "Unexpected duplicate transition".into(),
                ));
            }
        };
        sqlx::query("INSERT INTO outbox (user_id,body) VALUES ($1,$2)")
            .bind(id)
            .bind(reply)
            .execute(&mut *tx)
            .await?;
        tx.commit().await?;
        Ok(outcome)
    }
}
