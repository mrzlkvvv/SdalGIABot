package nimro

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

func ptr[T any](value T) *T { return &value }

func TestLookupPostsExpectedFormAndParsesReport(t *testing.T) {
	tests := []struct {
		name        string
		profile     domain.Profile
		path        string
		form        url.Values
		body        string
		contentType string
		want        []domain.Result
	}{
		{
			name: "legacy OGE positions",
			profile: domain.Profile{
				Program: domain.Grade9, LastName: "Иванов", FirstName: "Иван", PassportNumber: "0000123",
			},
			path: "/giaresult/tablresult.php",
			form: url.Values{
				"Lastname": {"Иванов"}, "Name": {"Иван"}, "SecondName": {""}, "DocNumber": {"0000123"},
			},
			body: `<table><tbody>
				<tr><td>Русский <b>язык</b></td><td>2026-06-05</td><td>28</td><td>4</td></tr>
				<tr><td>Итоговое собеседование</td><td>2026-02-11</td><td>0</td><td>Незачёт</td></tr>
				<tr><td>Другой предмет</td><td>2026-06-05</td><td>15</td><td>3</td></tr>
			</tbody></table>`,
			contentType: "text/html; charset=windows-1251",
			want: []domain.Result{
				{Exam: domain.OGE, Subject: "russian", ProviderSubject: "Русский язык", Score: ptr(uint32(28)), Grade: ptr(int16(4))},
				{Exam: domain.Interview, Subject: "interview", ProviderSubject: "Итоговое собеседование", Score: ptr(uint32(0)), Passed: ptr(false)},
				{Exam: domain.OGE, Subject: "unknown:другой предмет", ProviderSubject: "Другой предмет", Score: ptr(uint32(15)), Grade: ptr(int16(3))},
			},
		},
		{
			name: "EGE named columns",
			profile: domain.Profile{
				Program: domain.Grade11, LastName: "Иванов", FirstName: "Иван", RegistrationCode: "1234-5678-9012",
			},
			path: "/egeresult/tablresult.php",
			form: url.Values{
				"Lastname": {"Иванов"}, "Name": {"Иван"}, "idnomer": {"1234-5678-9012"},
			},
			body: `<table>
				<tr><th>Отметка</th><th>Предмет</th><th>Баллы</th></tr>
				<tr><td></td><td>Русский язык</td><td>86</td></tr>
				<tr><td>5</td><td>Математика (базовый уровень)</td><td>&mdash;</td></tr>
				<tr><td>Зачёт</td><td>Итоговое сочинение (изложение)</td><td>8</td></tr>
			</table>`,
			contentType: "text/html; charset=utf-8",
			want: []domain.Result{
				{Exam: domain.EGE, Subject: "russian", ProviderSubject: "Русский язык", Score: ptr(uint32(86))},
				{Exam: domain.EGE, Subject: "math_base", ProviderSubject: "Математика (базовый уровень)", Grade: ptr(int16(5))},
				{Exam: domain.Essay, Subject: "essay", ProviderSubject: "Итоговое сочинение (изложение)", Score: ptr(uint32(8)), Passed: ptr(true)},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.body
			if strings.Contains(tt.contentType, "windows-1251") {
				var err error
				body, err = charmap.Windows1251.NewEncoder().String(body)
				if err != nil {
					t.Fatal(err)
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != tt.path ||
					r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || !reflect.DeepEqual(r.PostForm, tt.form) {
					t.Errorf("unexpected request: %s %s %v", r.Method, r.URL, r.PostForm)
				}
				w.Header().Set("Content-Type", tt.contentType)
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			client := Client{BaseURL: server.URL, HTTP: server.Client()}
			report, err := client.Lookup(t.Context(), tt.profile)
			if err != nil {
				t.Fatal(err)
			}
			if report.ReceivedAt.IsZero() || !reflect.DeepEqual(report.Results, tt.want) {
				t.Fatalf("unexpected report: %+v", report)
			}
		})
	}
}

func TestParseResultsEmptyAndUnrecognized(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantError bool
	}{
		{"empty marker", "<p>Результаты не найдены.</p>", false},
		{"empty result table", "<table><tr><th>Предмет</th><th>Баллы</th><th>Оценка</th></tr></table>", false},
		{"unexpected page", "<p>Вход в систему</p>", true},
		{"changed columns", "<table><tr><td>Русский язык</td><td>28</td><td>4</td></tr></table>", true},
		{"invalid score", "<table><tr><td>Русский язык</td><td>2026-06-05</td><td>-</td><td>4</td></tr></table>", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results, err := parseResults(strings.NewReader(tt.body), domain.Grade9)
			if errors.Is(err, app.ErrReportFormat) != tt.wantError || len(results) != 0 || (!tt.wantError && err != nil) {
				t.Fatalf("results = %+v, error: %v", results, err)
			}
		})
	}
}

func TestLookupDoesNotFollowRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			t.Error("provider request followed redirect")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL, HTTP: server.Client()}
	_, err := client.Lookup(t.Context(), domain.Profile{Program: domain.Grade9})
	if !errors.Is(err, app.ErrReportFormat) {
		t.Fatalf("redirect error = %v", err)
	}
}
