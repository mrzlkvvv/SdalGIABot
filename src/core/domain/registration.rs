use super::Program;

#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum Step {
    Class,
    Region(Program),
    LastName(Program),
    FirstName(Program),
    Patronymic,
    Passport,
    RegistrationCode,
    Subjects(Program),
    Complete,
    UnsupportedRegion,
}

pub enum Answer<'a> {
    Class(Program),
    Region { novosibirsk: bool },
    Text(&'a str),
    Skip,
    Subjects(&'a [String]),
}

impl Step {
    /// None means invalid input. Persist the accepted field alongside the new step.
    pub fn advance(self, answer: &Answer<'_>) -> Option<Self> {
        use Answer as A;
        use Program::{GradeEleven, GradeNine};
        use Step as S;
        match (self, answer) {
            (S::Class, A::Class(program)) => Some(S::Region(*program)),
            (S::Region(p), A::Region { novosibirsk: true }) => Some(S::LastName(p)),
            (S::Region(_), A::Region { novosibirsk: false }) => Some(S::UnsupportedRegion),
            (S::LastName(p), A::Text(s)) if !s.trim().is_empty() => Some(S::FirstName(p)),
            (S::FirstName(p), A::Text(s)) if !s.trim().is_empty() => Some(match p {
                GradeNine => S::Patronymic,
                GradeEleven => S::RegistrationCode,
            }),
            (S::Patronymic, A::Skip) => Some(S::Passport),
            (S::Patronymic, A::Text(s)) if !s.trim().is_empty() => Some(S::Passport),
            (S::Passport, A::Text(s)) if !s.is_empty() && s.bytes().all(|c| c.is_ascii_digit()) => {
                Some(S::Subjects(GradeNine))
            }
            (S::RegistrationCode, A::Text(s)) if !s.trim().is_empty() => {
                Some(S::Subjects(GradeEleven))
            }
            (S::Subjects(_), A::Subjects(ids))
                if !ids.is_empty() && ids.iter().all(|id| !id.trim().is_empty()) =>
            {
                Some(S::Complete)
            }
            _ => None,
        }
    }
}
