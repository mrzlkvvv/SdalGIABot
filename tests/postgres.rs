use sdal_gia_bot::{
    adapters::postgres::{PostgresRegistration, connect},
    application::{
        AccountId,
        registration::{Handling, register},
    },
    domain::{
        Program,
        registration::{Answer, Step},
    },
};
use sqlx::types::Uuid;

#[tokio::test]
#[ignore = "requires an empty disposable database in TEST_DATABASE_URL"]
async fn migrations_and_registration() {
    let url = std::env::var("TEST_DATABASE_URL").unwrap();
    let (a, b) = tokio::try_join!(connect(&url), connect(&url)).unwrap();
    let pool = connect(&url).await.unwrap();
    let applied: i64 = sqlx::query_scalar("SELECT count(*) FROM _sqlx_migrations WHERE success")
        .fetch_one(&pool)
        .await
        .unwrap();
    assert_eq!(applied, 1);
    let id: Uuid =
        sqlx::query_scalar("INSERT INTO users(service,external_id) VALUES ('test',1) RETURNING id")
            .fetch_one(&pool)
            .await
            .unwrap();
    let account = AccountId(id.as_u128());
    let mut first = PostgresRegistration(a);
    let mut second = PostgresRegistration(b);
    let class = Answer::Class(Program::GradeNine);
    let (one, two) = tokio::try_join!(
        register(&mut first, account, "class", &class),
        register(&mut second, account, "class", &class)
    )
    .unwrap();
    let applied = Handling::Applied(Step::Region(Program::GradeNine));
    assert!(
        (one == applied && two == Handling::Duplicate)
            || (two == applied && one == Handling::Duplicate)
    );
    assert_eq!(
        register(&mut first, account, "class", &class)
            .await
            .unwrap(),
        Handling::Duplicate
    );
    let replies: i64 = sqlx::query_scalar("SELECT count(*) FROM outbox")
        .fetch_one(&pool)
        .await
        .unwrap();
    assert_eq!(replies, 1);
    sqlx::query("ALTER TABLE outbox ADD CONSTRAINT simulate_failure CHECK (false) NOT VALID")
        .execute(&pool)
        .await
        .unwrap();
    let region = Answer::Region { novosibirsk: true };
    assert!(
        register(&mut first, account, "region", &region)
            .await
            .is_err()
    );
    let state: (String,Option<i16>,i64) = sqlx::query_as("SELECT step,region_code,(SELECT count(*) FROM inbound_events) FROM registrations JOIN users ON user_id=id").fetch_one(&pool).await.unwrap();
    assert_eq!(state, ("region".into(), None, 1));
    sqlx::query("ALTER TABLE outbox DROP CONSTRAINT simulate_failure")
        .execute(&pool)
        .await
        .unwrap();
    let subjects = ["math".to_owned(), "math".to_owned()];
    for (event, answer) in [
        ("region", region),
        ("surname", Answer::Text("Тест")),
        ("name", Answer::Text("Пример")),
        ("skip", Answer::Skip),
        ("passport", Answer::Text("000000")),
        ("subjects", Answer::Subjects(&subjects)),
    ] {
        assert!(matches!(
            register(&mut first, account, event, &answer).await.unwrap(),
            Handling::Applied(_)
        ));
    }
    let subscription: (String, String, i16) =
        sqlx::query_as("SELECT exam_type,subject,region_code FROM subscriptions")
            .fetch_one(&pool)
            .await
            .unwrap();
    assert_eq!(subscription, ("oge".into(), "math".into(), 54));
}
