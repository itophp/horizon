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
	UpdateTemplate(context.Context, string, Template) error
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
type VacationList struct {
	Item []struct {
		ID   int64
		Name []Text
	}
}
type Template struct {
	Vacations *VacationList `json:"vacation_list,omitempty"`
	Name      []Text        `json:"template_name"`
	Content   struct {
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
	Options                             []Option
	Placeholder                         []Text
	UnPrint                             bool
	ID, Type                            string
	Title                               []Text
	Required                            bool
	DateType                            string
	Tip, LinkTitle, LinkURL             string
	Multiple, Workdays                  bool
	Attendance, Distance, PerDaySeconds int
	Children                            []Field
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

var controlTypes = map[string]string{
	"text": "Text", "phone": "Text", "formula": "Text",
	"textarea": "Textarea", "punch": "Textarea", "shift": "Textarea",
	"single": "Selector", "multi": "Selector", "number": "Number", "money": "Money",
	"file": "File", "image": "File", "date": "Date", "datetime": "Date", "table": "Table",
	"member": "Contact", "department": "Contact", "duration": "DateRange", "tips": "Tips",
	"location": "Location", "related": "RelatedApproval", "bank": "BankAccount",
	"vacation": "Vacation", "business_trip": "Attendance", "out": "Attendance", "overtime": "Attendance",
}

// ControlType selects the same WeCom control for template IDs, properties and
// submitted values. Unknown types have no mapping and cannot be published.
func ControlType(kind string) string { return controlTypes[kind] }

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
		v.Property.Type = ControlType(field.Type)
		switch v.Property.Type {
		case "Text", "Textarea", "Money", "Number", "RelatedApproval", "BankAccount", "Vacation":
			// These controls have no additional template configuration.
		case "Selector":
			config["selector"] = Selector{Type: field.Type, Options: field.Options}
		case "File":
			config["file"] = map[string]int{"is_only_photo": bit(field.Type == "image")}
		case "Contact":
			mode, kind := "user", "single"
			if field.Type == "department" {
				mode = "department"
			}
			if field.Multiple {
				kind = "multi"
			}
			config["contact"] = map[string]string{"mode": mode, "type": kind}
		case "Location":
			config["location"] = map[string]int{"distance": field.Distance}
		case "Tips":
			parts := []any{}
			if field.Tip != "" {
				parts = append(parts, map[string]any{"type": 1, "content": map[string]any{"plain_text": map[string]string{"content": field.Tip}}})
			}
			if field.LinkURL != "" {
				parts = append(parts, map[string]any{"type": 2, "content": map[string]any{"link": map[string]string{"title": field.LinkTitle, "url": field.LinkURL}}})
			}
			config["tips"] = map[string]any{"tips_content": []any{map[string]any{"lang": "zh_CN", "text": map[string]any{"sub_text": parts}}}}
		case "Attendance", "DateRange":
			precision := field.DateType
			if precision == "day" {
				precision = "halfday"
			}
			period := map[string]any{"type": precision, "official_holiday": bit(field.Workdays), "perday_duration": field.PerDaySeconds}
			if v.Property.Type == "DateRange" {
				config["date_range"] = period
			} else {
				config["attendance"] = map[string]any{"type": field.Attendance, "date_range": period}
			}
		case "Date":
			if field.DateType != "day" && field.DateType != "hour" {
				return nil, errors.New("approval: invalid date precision")
			}
			config["date"] = map[string]string{"type": field.DateType}
		case "Table":
			if inTable || len(field.Children) == 0 {
				return nil, errors.New("approval: invalid table children")
			}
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

func (c *Connection) UpdateTemplate(ctx context.Context, id string, t Template) error {
	req := map[string]any{"template_id": id, "template_name": t.Name, "template_content": t.Content}
	// The update response acknowledges the write without returning a template ID.
	return c.post(ctx, "/oa/approval/update_template", req, &struct{}{}, true)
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
	Users                   map[int64]string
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
	Members     []Member       `json:"members,omitempty"`
	Departments []Department   `json:"departments,omitempty"`
	Related     []Related      `json:"related_approval,omitempty"`
	Location    map[string]any `json:"location,omitempty"`
	Bank        map[string]any `json:"bank_account,omitempty"`
	Range       map[string]any `json:"date_range,omitempty"`
	Attendance  map[string]any `json:"attendance,omitempty"`
	Vacation    map[string]any `json:"vacation,omitempty"`
	Selector    *Selector      `json:"selector,omitempty"`
	Text        string         `json:"text,omitempty"`
	Number      string         `json:"new_number,omitempty"`
	Money       string         `json:"new_money,omitempty"`
	Date        *Date          `json:"date,omitempty"`
	Files       []File         `json:"files,omitempty"`
	Rows        []Row          `json:"children,omitempty"`
}
type Member struct {
	UserID string `json:"userid"`
	Name   string `json:"name"`
}
type Department struct {
	ID   string `json:"openapi_id"`
	Name string `json:"name"`
}
type Related struct {
	Number string `json:"sp_no"`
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

func (s Submission) mapUsers(ids []int64) ([]string, error) {
	users := make([]string, len(ids))
	for i, id := range ids {
		user := s.Users[id]
		if user == "" {
			return nil, ErrMapping
		}
		users[i] = user
	}
	return users, nil
}

// Submit uses only the approver/notifyer protocol. Its attr values are NOT
// interchangeable with the newer process_list.apv_rel response field.
func (c *Connection) Submit(ctx context.Context, s Submission) (string, error) {
	creator := s.Users[s.CreatorID]
	if creator == "" || s.DepartmentID <= 0 {
		return "", ErrMapping
	}
	req := submission{Creator: creator, Department: s.DepartmentID, Template: s.TemplateID}
	var err error
	if len(s.Nodes) == 0 {
		return "", errors.New("approval: no explicit approval nodes")
	}
	for _, node := range s.Nodes {
		users, err := s.mapUsers(node.AccountIDs)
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
		req.Copies, err = s.mapUsers(s.Copies)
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
