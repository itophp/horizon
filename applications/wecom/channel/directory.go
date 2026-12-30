package channel

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"horizon/applications/identity/port"
)

// CorpKey scopes contact identifiers independently of app credentials.
func (c *Connection) CorpKey() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Tenant()+"\x00"+c.settings.Corp)))
}

func (c *Connection) Departments(ctx context.Context) ([]port.Department, error) {
	var list struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"department_id"`
	}
	if err := c.request(ctx, "/department/simplelist", url.Values{}, "", nil, false, &list); err != nil {
		return nil, err
	}
	if len(list.Items) == 0 {
		return nil, ErrUnavailable
	}
	result := make([]port.Department, 0, len(list.Items))
	seen := map[int64]bool{}
	for _, entry := range list.Items {
		if entry.ID <= 0 || seen[entry.ID] {
			return nil, ErrUnavailable
		}
		seen[entry.ID] = true
		department, err := c.Department(ctx, entry.ID)
		if err != nil {
			return nil, err
		}
		result = append(result, department)
	}
	return result, nil
}

type DirectoryMember = port.Member

func (c *Connection) Department(ctx context.Context, id int64) (port.Department, error) {
	var detail struct {
		Department struct {
			ID       int64  `json:"id"`
			ParentID *int64 `json:"parentid"`
			Name     string `json:"name"`
		} `json:"department"`
	}
	if err := c.request(ctx, "/department/get", url.Values{"id": {strconv.FormatInt(id, 10)}}, "", nil, false, &detail); err != nil {
		return port.Department{}, err
	}
	d := detail.Department
	if d.ID != id || strings.TrimSpace(d.Name) == "" || d.ParentID == nil || *d.ParentID < 0 {
		return port.Department{}, ErrUnavailable
	}
	return port.Department{ID: d.ID, ParentID: *d.ParentID, Name: d.Name}, nil
}

// Only an explicit unknown UserID indicates absence. Missing visibility or an
// unavailable address book must never be treated as an invitation to write.
func (c *Connection) Lookup(ctx context.Context, id string) (port.Member, bool, error) {
	member, err := c.Member(ctx, id)
	var api *APIError
	if errors.As(err, &api) && !api.TokenRequest && api.Code == 60111 {
		return port.Member{}, false, nil
	}
	return member, err == nil, err
}

func (c *Connection) CreateMember(ctx context.Context, m port.NewMember) error {
	body := map[string]any{"userid": m.UserID, "name": m.Name, "mobile": m.Mobile,
		"department": []int64{m.DepartmentID}, "main_department": m.DepartmentID, "position": m.Position, "to_invite": false}
	err := c.post(ctx, "/user/create", body, &struct{}{}, true)
	if errors.Is(err, ErrUnknown) {
		return port.ErrMemberUncertain
	}
	return err
}

// /user/delete is a write even though the upstream API uses GET. An
// unparseable response must never be reported as removal or retried blindly.
func (c *Connection) DeleteMember(ctx context.Context, id string) error {
	err := c.request(ctx, "/user/delete", url.Values{"userid": {id}}, "", nil, true, &struct{}{})
	var api *APIError
	switch {
	case errors.Is(err, ErrUnknown):
		return port.ErrRemovalUncertain
	case errors.As(err, &api):
		return &port.MemberDeleteError{Code: api.Code, TokenRequest: api.TokenRequest}
	}
	return err
}

func (c *Connection) DepartmentMembers(ctx context.Context, id int64) ([]DirectoryMember, error) {
	var response struct {
		Users []DirectoryMember `json:"userlist"`
	}
	err := c.request(ctx, "/user/list", url.Values{"department_id": {strconv.FormatInt(id, 10)}}, "", nil, false, &response)
	if err != nil {
		return nil, err
	}
	if response.Users == nil {
		return nil, ErrUnavailable
	}
	for _, u := range response.Users {
		if strings.TrimSpace(u.UserID) == "" {
			return nil, ErrUnavailable
		}
	}
	return response.Users, nil
}

func (c *Connection) Member(ctx context.Context, userid string) (DirectoryMember, error) {
	var result DirectoryMember
	if err := c.request(ctx, "/user/get", url.Values{"userid": {userid}}, "", nil, false, &result); err != nil {
		return DirectoryMember{}, err
	}
	if result.UserID == "" || !strings.EqualFold(result.UserID, userid) {
		return DirectoryMember{}, ErrUnavailable
	}
	return result, nil
}
