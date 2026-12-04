use super::AccountId;

pub trait Accounts {
    type Error;

    /// Idempotent transaction, cascading to all account-owned rows.
    fn delete_account(&mut self, account: AccountId) -> Result<(), Self::Error>;
}
