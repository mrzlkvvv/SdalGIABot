pub mod registration;
pub mod results;
pub mod subscriptions;

#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum Program {
    GradeNine,
    GradeEleven,
}

#[derive(Clone, Copy, PartialEq, Eq, Debug)]
pub enum Exam {
    Oge,
    Ege,
    FinalInterview,
    FinalEssay,
}

impl Exam {
    pub fn program(self) -> Program {
        match self {
            Self::Oge | Self::FinalInterview => Program::GradeNine,
            Self::Ege | Self::FinalEssay => Program::GradeEleven,
        }
    }
}

impl results::ExamResult {
    pub fn exam(&self) -> Exam {
        match self {
            Self::Oge { .. } => Exam::Oge,
            Self::Ege { .. } => Exam::Ege,
            Self::FinalInterview { .. } => Exam::FinalInterview,
            Self::FinalEssay { .. } => Exam::FinalEssay,
        }
    }
}
