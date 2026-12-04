use std::time::SystemTime;

use super::AccountId;
use crate::domain::{Exam, results::ExamResult};

/// The job ID binds this lookup to a specific subscription incarnation.
pub struct Check {
    pub job_id: u128,
    /// Unique to this lease, including when a worker reclaims the same job.
    pub claim_id: u128,
    pub account: AccountId,
    pub exam: Exam,
    pub subject: String,
}

pub struct Observation {
    pub result: ExamResult,
    pub received_at: SystemTime,
    /// Regional calendar year at receipt of the provider response, retained across retries.
    pub received_year: i32,
}

pub trait Provider {
    type Error;
    fn lookup(&mut self, check: &Check) -> Result<Option<Observation>, Self::Error>;
}

#[derive(Debug, PartialEq, Eq)]
pub enum CheckOutcome {
    Pending,
    Changed,
    Unchanged,
    Obsolete,
    ProgramConflict,
}

pub trait ResultStore {
    type Error;
    /// Lock the job and return Obsolete for an expired or superseded claim.
    /// Guard the job, account and live subscription in the same transaction as
    /// the year/program check, result upsert, conditional removal and outbox insert.
    fn record(
        &mut self,
        check: &Check,
        observation: Observation,
        remove_subscription: bool,
    ) -> Result<CheckOutcome, Self::Error>;
}

#[derive(Debug, PartialEq, Eq)]
pub enum CheckError<P, S> {
    Provider(P),
    UnexpectedExam,
    Storage(S),
}

pub fn check_result<P: Provider, S: ResultStore>(
    provider: &mut P,
    store: &mut S,
    check: &Check,
) -> Result<CheckOutcome, CheckError<P::Error, S::Error>> {
    let Some(observation) = provider.lookup(check).map_err(CheckError::Provider)? else {
        return Ok(CheckOutcome::Pending);
    };
    if observation.result.exam() != check.exam {
        return Err(CheckError::UnexpectedExam);
    }
    let remove = observation.result.should_remove_subscription();
    store
        .record(check, observation, remove)
        .map_err(CheckError::Storage)
}
