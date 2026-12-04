use std::{env, process::ExitCode};

#[tokio::main]
async fn main() -> ExitCode {
    if env::args_os().skip(1).eq(["--version"]) {
        println!("bot {}", env!("CARGO_PKG_VERSION"));
        return ExitCode::SUCCESS;
    }
    let _pool = match sdal_gia_bot::adapters::postgres::connect_from_env().await {
        Ok(pool) => pool,
        Err(message) => {
            eprintln!("{message}");
            return ExitCode::FAILURE;
        }
    };
    eprintln!("Запуск bot недоступен до подключения Telegram.");
    ExitCode::FAILURE
}
