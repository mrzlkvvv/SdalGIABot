package app

import (
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
	"testing"
)

func TestOGEGradeBeforeScore(t *testing.T) {
	grade := int16(4)
	for score, want := range map[uint32]string{
		0: "4 (0 баллов)", 1: "4 (1 балл)", 11: "4 (11 баллов)", 14: "4 (14 баллов)",
		21: "4 (21 балл)", 22: "4 (22 балла)", 28: "4 (28 баллов)",
	} {
		row := ResultRow{Exam: domain.OGE, Grade: &grade, Score: &score}
		if got := row.value(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
