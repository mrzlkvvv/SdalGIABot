use super::AccountId;
use crate::domain::registration::{Answer, Step};

#[derive(Debug, PartialEq, Eq)]
pub enum Handling {
    Applied(Step),
    Invalid(Step),
    Duplicate,
}

pub trait RegistrationStore {
    type Error;

    /// Deduplicate the messenger event, lock the registration, call the transition,
    /// persist accepted input and queue the reply in one transaction.
    fn apply_once(
        &mut self,
        account: AccountId,
        event: &str,
        answer: &Answer<'_>,
        transition: impl FnOnce(Step) -> Handling + Send,
    ) -> impl Future<Output = Result<Handling, Self::Error>> + Send;
}

pub async fn register<S: RegistrationStore>(
    store: &mut S,
    account: AccountId,
    event: &str,
    answer: &Answer<'_>,
) -> Result<Handling, S::Error> {
    store
        .apply_once(account, event, answer, |step| match step.advance(answer) {
            Some(next) => Handling::Applied(next),
            None => Handling::Invalid(step),
        })
        .await
}
