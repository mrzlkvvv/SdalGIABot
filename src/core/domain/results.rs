#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OgeGrade {
    Two,
    Three,
    Four,
    Five,
}

impl OgeGrade {
    pub fn from_number(value: u8) -> Option<Self> {
        match value {
            2 => Some(Self::Two),
            3 => Some(Self::Three),
            4 => Some(Self::Four),
            5 => Some(Self::Five),
            _ => None,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct EgeScore(u8);

impl EgeScore {
    pub fn new(value: u8) -> Option<Self> {
        (value <= 100).then_some(Self(value))
    }

    pub fn value(self) -> u8 {
        self.0
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Credit {
    Passed,
    Failed,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ExamResult {
    Oge { points: u32, grade: OgeGrade },
    Ege { score: EgeScore },
    FinalEssay { points: u32, credit: Credit },
    FinalInterview { points: u32, credit: Credit },
}

impl ExamResult {
    /// Applies only to the subscription for the subject of this result.
    pub fn should_remove_subscription(&self) -> bool {
        match self {
            Self::Oge { grade, .. } => {
                matches!(grade, OgeGrade::Three | OgeGrade::Four | OgeGrade::Five)
            }
            Self::Ege { .. } => false,
            Self::FinalEssay { credit, .. } | Self::FinalInterview { credit, .. } => {
                *credit == Credit::Passed
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn oge_subscription_depends_on_grade() {
        for (number, grade, remove) in [
            (2, OgeGrade::Two, false),
            (3, OgeGrade::Three, true),
            (4, OgeGrade::Four, true),
            (5, OgeGrade::Five, true),
        ] {
            assert_eq!(OgeGrade::from_number(number), Some(grade));
            let result = ExamResult::Oge { points: 12, grade };
            assert_eq!(result.should_remove_subscription(), remove, "{grade:?}");
        }
        for number in [0, 1, 6, u8::MAX] {
            assert_eq!(OgeGrade::from_number(number), None);
        }
    }

    #[test]
    fn every_valid_ege_score_keeps_the_subscription() {
        for value in 0..=100 {
            let score = EgeScore::new(value).unwrap();
            assert_eq!(score.value(), value);
            assert!(!ExamResult::Ege { score }.should_remove_subscription());
        }
        for value in [101, u8::MAX] {
            assert_eq!(EgeScore::new(value), None);
        }
    }

    #[test]
    fn essay_and_interview_subscriptions_depend_on_credit() {
        for (credit, remove) in [(Credit::Passed, true), (Credit::Failed, false)] {
            for result in [
                ExamResult::FinalEssay { points: 5, credit },
                ExamResult::FinalInterview { points: 5, credit },
            ] {
                assert_eq!(result.should_remove_subscription(), remove, "{result:?}");
            }
        }
    }
}
