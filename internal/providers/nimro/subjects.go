package nimro

import (
	"strings"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

var subjectKeys = map[string]string{
	"русский язык":                    "russian",
	"математика":                      "math",
	"математика (базовый уровень)":    "math_base",
	"математика базовая":              "math_base",
	"базовая математика":              "math_base",
	"математика (профильный уровень)": "math_profile",
	"математика профильная":           "math_profile",
	"профильная математика":           "math_profile",
	"физика":            "physics",
	"химия":             "chemistry",
	"биология":          "biology",
	"история":           "history",
	"география":         "geography",
	"обществознание":    "social_studies",
	"литература":        "literature",
	"информатика":       "informatics",
	"информатика и икт": "informatics",
	"английский язык":   "english",
	"немецкий язык":     "german",
	"французский язык":  "french",
	"испанский язык":    "spanish",
	"китайский язык":    "chinese",
}

func examSubject(program domain.Program, name string) (domain.Exam, string) {
	name = normalize(name)
	switch {
	case program == domain.Grade9 && (name == "итоговое собеседование" || name == "итоговое собеседование по русскому языку"):
		return domain.Interview, domain.Interview.AutomaticSubject()
	case program == domain.Grade11 && (name == "итоговое сочинение" || name == "итоговое сочинение (изложение)"):
		return domain.Essay, domain.Essay.AutomaticSubject()
	}
	if key := subjectKeys[name]; key != "" {
		return program.MainExam(), key
	}
	return program.MainExam(), "unknown:" + name
}

func normalize(value string) string {
	return strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(value), " ")), "ё", "е")
}
