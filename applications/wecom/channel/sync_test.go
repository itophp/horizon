package channel

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestApprovalNumbersShortPage(t *testing.T) {
	_, conn := loadConfig(t)
	server(t, conn.Connection, func(w http.ResponseWriter, r *http.Request) {
		var params struct {
			Start  int64  `json:"starttime"`
			End    int64  `json:"endtime"`
			Cursor string `json:"new_cursor"`
		}
		if r.URL.Path != "/oa/getapprovalinfo" || json.NewDecoder(r.Body).Decode(&params) != nil || params.Start != 10 || params.End != 50 {
			t.Error("unexpected batch request")
		}
		switch params.Cursor {
		case "":
			io.WriteString(w, `{"errcode":0,"sp_no_list":["0001"],"new_next_cursor":"abc"}`)
		case "abc":
			io.WriteString(w, `{"errcode":0,"sp_no_list":["0002"]}`)
		default:
			io.WriteString(w, `{"errcode":0,"new_next_cursor":"stuck"}`)
		}
	})
	read := func(cursor string) ([]string, string, error) {
		return conn.ApprovalNumbers(t.Context(), time.Unix(10, 0), time.Unix(50, 0), cursor)
	}
	first, next, err := read("")
	if err != nil || len(first) != 1 || first[0] != "0001" || next != "abc" {
		t.Fatal(first, next, err)
	}
	second, end, err := read(next)
	if err != nil || len(second) != 1 || second[0] != "0002" || end != "" {
		t.Fatal(second, end, err)
	}
	if _, _, err = read("stuck"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("expected stalled cursor failure", err)
	}
}
