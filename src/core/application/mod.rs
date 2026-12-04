pub mod accounts;
pub mod notifications;
pub mod registration;
pub mod updates;

/// Internal account incarnation, distinct from a messenger's reusable chat ID.
#[derive(Clone, Copy, PartialEq, Eq, Hash)]
pub struct AccountId(pub u128);
