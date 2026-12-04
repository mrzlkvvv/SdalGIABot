use sdal_gia_bot::application::{
    AccountId, accounts::Accounts, notifications::*, registration::*, updates::*,
};
use sdal_gia_bot::domain::{
    Exam, Program,
    registration::{Answer, Step},
    results::{ExamResult, OgeGrade},
    subscriptions::*,
};
use std::time::{Duration, SystemTime};

#[test]
fn validity_ends_at_the_anniversary() {
    assert_eq!(anniversary_day(2, 29), 28);
    assert_eq!(anniversary_day(2, 28), 28);
    assert_eq!(anniversary_day(12, 31), 31);
    let opened = SystemTime::UNIX_EPOCH;
    let expires = opened + Duration::from_secs(365 * 86400);
    assert!(is_active(opened, expires, opened));
    assert!(is_active(
        opened,
        expires,
        expires - Duration::from_nanos(1)
    ));
    assert!(!is_active(opened, expires, expires));
}

struct Registration {
    step: Step,
    processed: Vec<String>,
}

impl RegistrationStore for Registration {
    type Error = ();
    async fn apply_once(
        &mut self,
        _: AccountId,
        event: &str,
        _: &Answer<'_>,
        transition: impl FnOnce(Step) -> Handling + Send,
    ) -> Result<Handling, ()> {
        if self.processed.iter().any(|id| id == event) {
            return Ok(Handling::Duplicate);
        }
        let outcome = transition(self.step);
        if let Handling::Applied(next) = outcome {
            self.step = next;
        }
        self.processed.push(event.to_owned());
        Ok(outcome)
    }
}

#[tokio::test]
async fn replay_cannot_advance_a_second_field() {
    let mut store = Registration {
        step: Step::LastName(Program::GradeNine),
        processed: vec![],
    };
    let input = Answer::Text("Тест");
    assert_eq!(
        register(&mut store, AccountId(1), "a", &input).await,
        Ok(Handling::Applied(Step::FirstName(Program::GradeNine)))
    );
    assert_eq!(
        register(&mut store, AccountId(1), "a", &input).await,
        Ok(Handling::Duplicate)
    );
    assert_eq!(store.step, Step::FirstName(Program::GradeNine));
}

#[test]
fn registration_routes_both_programs_and_rejects_unsupported_regions() {
    for program in [Program::GradeNine, Program::GradeEleven] {
        let region = Step::Class.advance(&Answer::Class(program)).unwrap();
        assert_eq!(
            region.advance(&Answer::Region { novosibirsk: false }),
            Some(Step::UnsupportedRegion)
        );
        let last = region
            .advance(&Answer::Region { novosibirsk: true })
            .unwrap();
        let first = last.advance(&Answer::Text("Тест")).unwrap();
        let field = first.advance(&Answer::Text("Пример")).unwrap();
        let subjects = match program {
            Program::GradeNine => {
                let passport = field.advance(&Answer::Skip).unwrap();
                assert_eq!(passport.advance(&Answer::Text("abc")), None);
                passport.advance(&Answer::Text("0000000")).unwrap()
            }
            Program::GradeEleven => field.advance(&Answer::Text("synthetic")).unwrap(),
        };
        assert_eq!(subjects.advance(&Answer::Subjects(&[])), None);
        assert_eq!(
            subjects.advance(&Answer::Subjects(&["math".into()])),
            Some(Step::Complete)
        );
    }
}

struct Store {
    account: Option<AccountId>,
    sent: bool,
    results: usize,
}

impl Accounts for Store {
    type Error = ();
    fn delete_account(&mut self, account: AccountId) -> Result<(), ()> {
        if self.account == Some(account) {
            self.account = None;
            self.results = 0;
        }
        Ok(())
    }
}

impl DeliveryStore for Store {
    fn mark_sent(&mut self, _: AccountId, _: u128) -> Result<(), ()> {
        self.sent = true;
        Ok(())
    }
}

impl ResultStore for Store {
    type Error = ();
    fn record(
        &mut self,
        check: &Check,
        observation: Observation,
        remove: bool,
    ) -> Result<CheckOutcome, ()> {
        if self.account != Some(check.account) {
            return Ok(CheckOutcome::Obsolete);
        }
        assert_eq!(check.claim_id, 2);
        assert_eq!(
            observation.received_at,
            SystemTime::UNIX_EPOCH + Duration::from_secs(RECEIPT_UNIX_SECONDS)
        );
        assert_eq!(observation.received_year, 2026);
        assert!(remove);
        self.results += 1;
        Ok(CheckOutcome::Changed)
    }
}

struct FakeMessenger(Result<(), SendError<()>>);
impl Messenger for FakeMessenger {
    type Error = ();
    fn send(&mut self, _: &Message<'_>) -> Result<(), SendError<()>> {
        std::mem::replace(&mut self.0, Ok(()))
    }
}
const RECEIPT_UNIX_SECONDS: u64 = 1_767_225_600; // 2026-01-01 UTC

struct FakeProvider;
impl Provider for FakeProvider {
    type Error = ();
    fn lookup(&mut self, _: &Check) -> Result<Option<Observation>, ()> {
        Ok(Some(Observation {
            result: ExamResult::Oge {
                points: 15,
                grade: OgeGrade::Three,
            },
            received_at: SystemTime::UNIX_EPOCH + Duration::from_secs(RECEIPT_UNIX_SECONDS),
            received_year: 2026,
        }))
    }
}

#[test]
fn blocked_recipient_is_deleted_and_late_result_is_obsolete() {
    let account = AccountId(1);
    let mut store = Store {
        account: Some(account),
        sent: false,
        results: 0,
    };
    let check = Check {
        job_id: 1,
        claim_id: 2,
        account,
        exam: Exam::Oge,
        subject: "math".into(),
    };
    assert_eq!(
        check_result(&mut FakeProvider, &mut store, &check),
        Ok(CheckOutcome::Changed)
    );
    let message = Message {
        account,
        outbox_id: 1,
        body: "Тест",
    };
    let mut messenger = FakeMessenger(Err(SendError::BlockedByUser));
    assert_eq!(deliver(&mut messenger, &mut store, &message), Ok(()));
    assert!(store.account.is_none());
    assert_eq!(
        check_result(&mut FakeProvider, &mut store, &check),
        Ok(CheckOutcome::Obsolete)
    );
    assert_eq!(store.results, 0);
    assert!(!store.sent);
}

#[test]
fn other_delivery_errors_preserve_account_and_pending_message() {
    let account = AccountId(1);
    let mut store = Store {
        account: Some(account),
        sent: false,
        results: 1,
    };
    let message = Message {
        account,
        outbox_id: 1,
        body: "Тест",
    };
    let mut messenger = FakeMessenger(Err(SendError::Other(())));
    assert_eq!(
        deliver(&mut messenger, &mut store, &message),
        Err(DeliveryError::Messenger(()))
    );
    assert!(store.account == Some(account));
    assert!(!store.sent);
    assert_eq!(deliver(&mut messenger, &mut store, &message), Ok(()));
    assert!(store.sent);
}
