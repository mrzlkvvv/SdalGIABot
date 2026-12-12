package nimro

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html/charset"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

const (
	BaseURL       = "http://nscm.ru"
	maxReportSize = 1 << 20
)

type Client struct {
	HTTP    *http.Client
	BaseURL string
}

var _ app.Provider = (*Client)(nil)

func (*Client) ID() string { return domain.Nimro }

func (c *Client) Lookup(ctx context.Context, profile domain.Profile) (domain.Report, error) {
	request, err := c.request(ctx, profile)
	if err != nil {
		return domain.Report{}, err
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	client := *httpClient
	// Данные ученика и лимит очереди относятся к одному POST на заданный адрес.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return domain.Report{}, err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		status := response.StatusCode
		if status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
			return domain.Report{}, fmt.Errorf("nimro: HTTP %d", status)
		}
		return domain.Report{}, fmt.Errorf("%w: nimro HTTP %d", app.ErrReportFormat, status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxReportSize+1))
	if err != nil {
		return domain.Report{}, err
	}
	receivedAt := time.Now()
	if len(body) > maxReportSize {
		return domain.Report{}, fmt.Errorf("%w: nimro response exceeds %d bytes", app.ErrReportFormat, maxReportSize)
	}
	reader, err := charset.NewReader(bytes.NewReader(body), response.Header.Get("Content-Type"))
	if err != nil {
		return domain.Report{}, fmt.Errorf("%w: nimro response encoding: %w", app.ErrReportFormat, err)
	}
	results, err := parseResults(reader, profile.Program)
	if err != nil {
		return domain.Report{}, err
	}
	return domain.Report{ReceivedAt: receivedAt, Results: results}, nil
}

func (c *Client) request(ctx context.Context, profile domain.Profile) (*http.Request, error) {
	form := url.Values{
		"Lastname": {profile.LastName},
		"Name":     {profile.FirstName},
	}
	var path string
	switch profile.Program {
	case domain.Grade9:
		path = "giaresult/tablresult.php"
		form.Set("SecondName", profile.Patronymic)
		form.Set("DocNumber", profile.PassportNumber)
	case domain.Grade11:
		path = "egeresult/tablresult.php"
		form.Set("idnomer", profile.RegistrationCode)
	default:
		return nil, fmt.Errorf("%w: unsupported nimro program %d", app.ErrReportFormat, profile.Program)
	}
	base := c.BaseURL
	if base == "" {
		base = BaseURL
	}
	endpoint, err := url.JoinPath(base, path)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request, nil
}
