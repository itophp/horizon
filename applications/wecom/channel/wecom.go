package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// These are server-side transport models, not Gateway inputs. The application
// resolves the template binding and effective users before encoding a request.
type Provider interface {
	ApprovalNumbers(context.Context, time.Time, time.Time, string) ([]string, string, error)
	CreateTemplate(context.Context, Template) (string, error)
	GetTemplate(context.Context, string) (Template, error)
	Submit(context.Context, Submission) (string, error)
	Detail(context.Context, string) (Detail, error)
	Upload(context.Context, string, []byte) (string, error)
	Download(context.Context, string, int64) ([]byte, error)
}

var _ Provider = (*Connection)(nil)

type Text struct {
	Text string `json:"text"`
	Lang string `json:"lang"`
}
type Template struct {
	Name    []Text `json:"template_name"`
	Content struct {
		Controls []Control `json:"controls"`
	} `json:"template_content"`
}
type Control struct {
	Property struct {
		Type        string `json:"control"`
		ID          string `json:"id"`
		Title       []Text `json:"title"`
		Placeholder []Text `json:"placeholder,omitempty"`
		Required    int    `json:"require"`
		UnPrint     int    `json:"un_print"`
	} `json:"property"`
	Config json.RawMessage `json:"config"`
}

type Option struct {
	Key   string `json:"key"`
	Value *Text  `json:"value,omitempty"`
}
type Selector struct {
	Type    string   `json:"type"`
	Options []Option `json:"options"`
}

// Creation uses a single localized label. Template details can return a list of languages.
func (o *Option) UnmarshalJSON(data []byte) error {
	var v struct {
		Key   string
		Value json.RawMessage
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Key = v.Key
	if len(v.Value) == 0 {
		return nil
	}
	if v.Value[0] != '[' {
		return json.Unmarshal(v.Value, &o.Value)
	}
	var labels []Text
	if err := json.Unmarshal(v.Value, &labels); err != nil {
		return err
	}
	for _, label := range labels {
		if label.Lang == "zh_CN" {
			o.Value = &label
			return nil
		}
	}
	return errors.New("approval: selector label missing")
}

// Field IDs are stable channel IDs, not display names.
type Field struct {
	Options     []Option
	Placeholder []Text
	UnPrint     bool
	ID, Type    string
	Title       []Text
	Required    bool
	DateType    string
	Children    []Field
}

func buildControls(fields []Field, inTable bool) ([]Control, error) {
	controls := make([]Control, 0, len(fields))
	for _, field := range fields {
		var v Control
		v.Property.ID = field.ID
		v.Property.Title = field.Title
		v.Property.Placeholder = field.Placeholder
		if field.UnPrint {
			v.Property.UnPrint = 1
		}
		if field.Required {
			v.Property.Required = 1
		}
		config := map[string]any{}
		switch field.Type {
		case "text":
			v.Property.Type = "Text"
		case "textarea":
			v.Property.Type = "Textarea"
		case "single", "multi":
			v.Property.Type = "Selector"
			config["selector"] = Selector{Type: field.Type, Options: field.Options}
		case "money":
			v.Property.Type = "Money"
		case "number":
			v.Property.Type = "Number"
		case "file":
			v.Property.Type = "File"
			config["file"] = map[string]int{"is_only_photo": 0}
		case "date":
			v.Property.Type = "Date"
			if field.DateType != "day" && field.DateType != "hour" {
				return nil, errors.New("approval: invalid date precision")
			}
			config["date"] = map[string]string{"type": field.DateType}
		case "table":
			if inTable || len(field.Children) == 0 {
				return nil, errors.New("approval: invalid table children")
			}
			v.Property.Type = "Table"
			children, err := buildControls(field.Children, true)
			if err != nil {
				return nil, err
			}
			config["table"] = map[string]any{"children": children}
		default:
			return nil, fmt.Errorf("approval: unsupported field type %q", field.Type)
		}
		data, err := json.Marshal(config)
		if err != nil {
			return nil, err
		}
		v.Config = data
		controls = append(controls, v)
	}
	return controls, nil
}

func NewTemplate(name []Text, fields []Field) (Template, error) {
	t := Template{Name: name}
	controls, err := buildControls(fields, false)
	if err != nil {
		return Template{}, err
	}
	t.Content.Controls = controls
	return t, nil
}

func (c *Connection) CreateTemplate(ctx context.Context, t Template) (string, error) {
	var result struct {
		ID string `json:"template_id"`
	}
	if err := c.post(ctx, "/oa/approval/create_template", t, &result, true); err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", ErrUnknown
	}
	return result.ID, nil
}

func (c *Connection) GetTemplate(ctx context.Context, id string) (Template, error) {
	var t Template
	if err := c.post(ctx, "/oa/gettemplatedetail", map[string]string{"template_id": id}, &t, false); err != nil {
		return Template{}, err
	}
	if t.Content.Controls == nil {
		return Template{}, ErrUnavailable
	}
	return t, nil
}

type Node struct {
	Mode       string
	AccountIDs []int64
}
type Submission struct {
	CreatorID, DepartmentID int64
	TemplateID              string
	Nodes                   []Node
	Copies                  []int64
	NotifyType              int
	Contents                []Content
	Summaries               [][]Text
}

type Content struct {
	Control string `json:"control"`
	ID      string `json:"id"`
	Title   []Text `json:"title,omitempty"`
	Value   Value  `json:"value"`
}
type Value struct {
	Selector *Selector `json:"selector,omitempty"`
	Text     string    `json:"text,omitempty"`
	Number   string    `json:"new_number,omitempty"`
	Money    string    `json:"new_money,omitempty"`
	Date     *Date     `json:"date,omitempty"`
	Files    []File    `json:"files,omitempty"`
	Rows     []Row     `json:"children,omitempty"`
}
type Date struct {
	Type      string `json:"type"`
	Timestamp string `json:"s_timestamp"`
}
type File struct {
	ID string `json:"file_id"`
}
type Row struct {
	List []Content `json:"list"`
}

type approver struct {
	Attr  int      `json:"attr"`
	Users []string `json:"userid"`
}
type summary struct {
	Info []Text `json:"summary_info"`
}
type submission struct {
	Creator     string     `json:"creator_userid"`
	Department  int64      `json:"choose_department"`
	Template    string     `json:"template_id"`
	UseTemplate int        `json:"use_template_approver"`
	Approvers   []approver `json:"approver"`
	Copies      []string   `json:"notifyer,omitempty"`
	NotifyType  int        `json:"notify_type,omitempty"`
	Data        struct {
		Contents []Content `json:"contents"`
	} `json:"apply_data"`
	Summary []summary `json:"summary_list"`
}

func (c *Connection) mapUsers(ids []int64) ([]string, error) {
	users := make([]string, len(ids))
	for i, id := range ids {
		user, err := c.UserID(id)
		if err != nil {
			return nil, err
		}
		users[i] = user
	}
	return users, nil
}

// Submit uses only the approver/notifyer protocol. Its attr values are NOT
// interchangeable with the newer process_list.apv_rel response field.
func (c *Connection) Submit(ctx context.Context, s Submission) (string, error) {
	creator, err := c.UserID(s.CreatorID)
	if err != nil {
		return "", err
	}
	dept, err := c.DepartmentID(s.DepartmentID)
	if err != nil {
		return "", err
	}
	req := submission{Creator: creator, Department: dept, Template: s.TemplateID}
	if len(s.Nodes) == 0 {
		return "", errors.New("approval: no explicit approval nodes")
	}
	for _, node := range s.Nodes {
		users, err := c.mapUsers(node.AccountIDs)
		if err != nil {
			return "", err
		}
		if len(users) == 0 {
			return "", errors.New("approval: empty approval node")
		}
		var attr int
		switch node.Mode {
		case "single":
			if len(users) != 1 {
				return "", errors.New("approval: single node requires one account")
			}
			attr = 1
		case "any":
			attr = 1
		case "all":
			attr = 2
		default:
			return "", errors.New("approval: unsupported approval relation")
		}
		req.Approvers = append(req.Approvers, approver{attr, users})
	}
	if len(s.Copies) > 0 {
		if s.NotifyType == 0 {
			return "", errors.New("approval: notify_type required with copies")
		}
		req.Copies, err = c.mapUsers(s.Copies)
		if err != nil {
			return "", err
		}
		req.NotifyType = s.NotifyType
	}
	req.Data.Contents = s.Contents
	for _, line := range s.Summaries {
		req.Summary = append(req.Summary, summary{line})
	}
	var result struct {
		Number string `json:"sp_no"`
	}
	if err = c.post(ctx, "/oa/applyevent", req, &result, true); err != nil {
		return "", err
	}
	if result.Number == "" {
		return "", ErrUnknown
	}
	return result.Number, nil
}

// Detail retains nested channel structures until authorized projection by the
// application. Unknown fields in controls or comments must not silently vanish.
type Detail struct {
	Number    string          `json:"sp_no"`
	Name      string          `json:"sp_name"`
	Template  string          `json:"template_id"`
	Status    int             `json:"sp_status"`
	Time      int64           `json:"apply_time"`
	Applicant json.RawMessage `json:"applyer"`
	Form      json.RawMessage `json:"apply_data"`
	Process   json.RawMessage `json:"process_list"`
	Records   json.RawMessage `json:"sp_record"`
	Copies    json.RawMessage `json:"notifyer"`
	Comments  json.RawMessage `json:"comments"`
}

func (c *Connection) Detail(ctx context.Context, number string) (Detail, error) {
	var result struct {
		Info *Detail `json:"info"`
	}
	if err := c.post(ctx, "/oa/getapprovaldetail", map[string]string{"sp_no": number}, &result, false); err != nil {
		return Detail{}, err
	}
	if result.Info == nil || result.Info.Number == "" || result.Info.Number != number {
		return Detail{}, ErrUnavailable
	}
	return *result.Info, nil
}
