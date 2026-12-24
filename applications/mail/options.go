package mail

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
	"net"
	"os"
	"strings"
)

// Only outbound network policy is deployment-owned.
type Options struct{ AllowedEndpoints []string }

func OptionsFromEnv() (Options, error) {
	options := Options{}
	for _, endpoint := range strings.Split(os.Getenv("MAIL_ALLOWED_ENDPOINTS"), ",") {
		endpoint = strings.TrimSpace(endpoint)
		if endpoint == "" {
			continue
		}
		host, port, err := net.SplitHostPort(endpoint)
		if err != nil || host == "" || port == "" || strings.ContainsAny(endpoint, " \t\r\n/") {
			return options, errors.New("MAIL_ALLOWED_ENDPOINTS must be a comma-separated host:port list")
		}
		options.AllowedEndpoints = append(options.AllowedEndpoints, net.JoinHostPort(host, port))
	}
	return options, nil
}

type limits struct {
	MaxMessageBytes, MaxAttachmentBytes, MaxAttachments, SendMaxRecipients, SyncBatch, RetryMax int
}

func (m *Module) limits(ctx context.Context, tx pgx.Tx, tenant string) (limits, error) {
	values, err := m.ValuesWith(ctx, dbgen.New(tx), tenant, []string{"workspace:0"})
	if err != nil {
		return limits{}, err
	}
	return decodeLimits(values)
}

func decodeLimits(values map[string]governance.Value) (limits, error) {
	var out limits
	for key, dst := range map[string]*int{
		"mail.maxMessageBytes":    &out.MaxMessageBytes,
		"mail.maxAttachmentBytes": &out.MaxAttachmentBytes,
		"mail.maxAttachments":     &out.MaxAttachments,
		"mail.sendMaxRecipients":  &out.SendMaxRecipients,
		"mail.syncBatch":          &out.SyncBatch,
		"mail.retryMax":           &out.RetryMax,
	} {
		n, err := governance.Number(values[key].Raw)
		if err != nil {
			return limits{}, err
		}
		*dst = int(n)
	}
	return out, nil
}
