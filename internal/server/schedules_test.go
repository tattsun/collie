package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The form's preview of a single run: the moment a clock in the time zone
// shows the chosen time, or why it can't run then.
func TestScheduleTimesOnce(t *testing.T) {
	s := newTestServer(t, Options{})
	get := func(once, tz string) (int, string) {
		w := s.do("GET", "/api/schedules/times?"+url.Values{"once": {once}, "tz": {tz}}.Encode(), "", header("Authorization", "Bearer the-setup-token"))
		return w.Code, w.Body.String()
	}
	year := time.Now().Year() + 1
	tokyo := time.FixedZone("JST", 9*3600)
	at := time.Date(year, 7, 1, 9, 5, 0, 0, tokyo)
	code, body := get(at.Format("2006-01-02T15:04"), "Asia/Tokyo")
	var got struct{ Times []int64 }
	if err := json.Unmarshal([]byte(body), &got); code != http.StatusOK || err != nil || len(got.Times) != 1 || got.Times[0] != at.UnixMilli() {
		t.Fatalf("%d %s", code, body)
	}
	for once, want := range map[string]string{
		"2020-01-01T09:00": "that time has passed",
		"tomorrow":         "write the date and time as",
	} {
		if code, body := get(once, "Asia/Tokyo"); code == http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", once, code, body)
		}
	}
}
