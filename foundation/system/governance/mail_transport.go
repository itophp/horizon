package governance

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// MailRoute identifies a purpose owned by a trusted application. The caller
// supplies the installation and purpose from its own server-side definition.
type MailRoute struct {
	TenantID          string
	OwnerInstallation string
	Purpose           string
}

// MailSender is the non-secret snapshot saved with a queued message.
type MailSender struct {
	ID      int64  `json:"id"`
	Address string `json:"address"`
}

type MailMessage struct {
	Route     MailRoute
	Sender    MailSender
	To        string
	Subject   string
	Markdown  string
	MessageID string
}

var (
	ErrMailSenderUnavailable = errors.New("mail sender unavailable")
	ErrMailAmbiguous         = errors.New("mail delivery outcome unknown")
)

// MailTransport sends one authorized delivery. The caller owns the queue and
// retry policy. ResolveMailSender returns nil only for an unbound route.
type MailTransport interface {
	ResolveMailSender(context.Context, pgx.Tx, MailRoute) (*MailSender, error)
	SendMail(context.Context, MailMessage) error
}
