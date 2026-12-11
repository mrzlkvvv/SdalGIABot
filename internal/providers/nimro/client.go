package nimro

import (
	"context"
	"errors"
	"net/http"

	"github.com/mrzlkvvv/SdalGIABot/internal/app"
	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

type Client struct {
	HTTP    *http.Client
	BaseURL string
}

var _ app.Provider = (*Client)(nil)

func (*Client) ID() string { return domain.Nimro }

func (c *Client) Lookup(ctx context.Context, profile domain.Profile) (domain.Report, error) {
	// TODO: submit the program-specific form and parse the complete report.
	return domain.Report{}, errors.New("nimro: lookup not implemented")
}
