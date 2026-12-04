mod registration;

pub use registration::PostgresRegistration;
use sqlx::PgPool;

static MIGRATOR: sqlx::migrate::Migrator = sqlx::migrate!("sql/migrations");

pub async fn connect(url: &str) -> Result<PgPool, sqlx::Error> {
    let pool = PgPool::connect(url).await?;
    MIGRATOR.run(&pool).await?;
    Ok(pool)
}

pub async fn connect_from_env() -> Result<PgPool, &'static str> {
    let url = std::env::var("DATABASE_URL").map_err(|_| "Задайте DATABASE_URL.")?;
    connect(&url)
        .await
        .map_err(|_| "Не удалось подключиться к PostgreSQL или применить миграции.")
}
