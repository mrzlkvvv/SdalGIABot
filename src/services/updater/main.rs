use std::{env, process::ExitCode};

fn main() -> ExitCode {
    if env::args_os().skip(1).eq(["--version"]) {
        println!("updater {}", env!("CARGO_PKG_VERSION"));
        return ExitCode::SUCCESS;
    }
    eprintln!("Запуск updater недоступен до подключения НИМРО и PostgreSQL.");
    ExitCode::FAILURE
}
