use super::{AccountId, accounts::Accounts};

pub struct Message<'a> {
    pub account: AccountId,
    pub outbox_id: u128,
    pub body: &'a str,
}

pub enum SendError<E> {
    BlockedByUser,
    Other(E),
}

pub trait Messenger {
    type Error;
    fn send(&mut self, message: &Message<'_>) -> Result<(), SendError<Self::Error>>;
}

pub trait DeliveryStore: Accounts {
    fn mark_sent(&mut self, account: AccountId, outbox_id: u128) -> Result<(), Self::Error>;
}

#[derive(Debug, PartialEq, Eq)]
pub enum DeliveryError<M, S> {
    Messenger(M),
    Storage(S),
}

pub fn deliver<M: Messenger, S: DeliveryStore>(
    messenger: &mut M,
    store: &mut S,
    message: &Message<'_>,
) -> Result<(), DeliveryError<M::Error, S::Error>> {
    match messenger.send(message) {
        Ok(()) => store.mark_sent(message.account, message.outbox_id),
        Err(SendError::BlockedByUser) => store.delete_account(message.account),
        Err(SendError::Other(e)) => return Err(DeliveryError::Messenger(e)),
    }
    .map_err(DeliveryError::Storage)
}
