//! Storage represents instants in UTC. The database supplies validated date parts.

use std::time::SystemTime;

/// Day of the month at the anniversary, preserving the original UTC time of day.
pub fn anniversary_day(month: u8, day: u8) -> u8 {
    // The year following a leap day always has a 28-day February.
    if (month, day) == (2, 29) { 28 } else { day }
}

pub fn is_active(opened: SystemTime, expires: SystemTime, now: SystemTime) -> bool {
    opened <= now && now < expires
}
