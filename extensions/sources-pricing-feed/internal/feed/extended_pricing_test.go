package feed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReviewedTextFamiliesAndMediaRejection(t *testing.T) {
	for _, model := range []string{"glm-example", "kimi-example", "gemini-example", "grok-example", "DeepSeek-example"} {
		c := testConfig()
		c.Quotes[0].Models = []string{model}
		c.CNYPerCredit = "1"
		if err := c.Validate(); err != nil {
			t.Fatal(model, err)
		}
		s := source(t, strings.ReplaceAll(testSource, "gpt-example", model))
		got, err := convert(c, s, time.Now())
		if err != nil {
			t.Fatal(model, err)
		}
		m := got.Data.Models[0]
		if got.Data.Currency != "CNY" || m.Input != "0.5" || *m.Output != "2" || *m.CacheRead != "0.05" || m.CacheWrite != nil || *m.Cache1h != "0" {
			t.Fatalf("currency or optional prices: %+v", m)
		}
	}
	for _, model := range []string{"gemini-example-image", "gemini-example-live", "gemini-nano-banana", "grok-imagine-example", "grok-example-video", "glm-example-audio", "kimi-example-tts", "unsupported-example"} {
		c := testConfig()
		c.Quotes[0].Models = []string{model}
		if c.Validate() == nil {
			t.Fatal("accepted", model)
		}
	}
}

func TestDomesticCacheAndBaseTier(t *testing.T) {
	c := testConfig()
	c.CNYPerCredit = "1"
	c.Quotes[0].Models = []string{"kimi-example"}
	s := source(t, strings.ReplaceAll(testSource, "gpt-example", "kimi-example"))
	write, oneHour := json.Number("0.000006"), json.Number("0.000012")
	s.Data.Groups[0].Models[0].Pricing.CacheWrite = &write
	s.Data.Groups[0].Models[0].Pricing.Cache1h = &oneHour
	got, err := convert(c, s, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if *got.Data.Models[0].CacheWrite != "1.5" || *got.Data.Models[0].Cache1h != "3" {
		t.Fatal("cache TTL price lost")
	}
}

const validSchedule = `{"timezone":"Asia/Shanghai","weekdays_only":true,"periods":[{"start_time":"09:00:00","end_time":"12:00:00","multiplier":2},{"start_time":"14:00","end_time":"18:00","multiplier":3}]}`

func dynamicSource(t *testing.T) plazaResponse {
	s := source(t, strings.ReplaceAll(testSource, "gpt-example", "deepseek-example"))
	s.Data.Groups[0].Models[0].TimePricing = json.RawMessage(validSchedule)
	return s
}
func localTime(t *testing.T, clock string) time.Time {
	t.Helper()
	v, e := time.Parse(time.RFC3339, clock)
	if e != nil {
		t.Fatal(e)
	}
	return v
}

func TestCurrentSlotBoundariesAndWeekends(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = []string{"deepseek-example"}
	cases := []struct{ at, want string }{
		{"2026-11-30T08:59:59+08:00", "1"}, {"2026-11-30T09:00:00+08:00", "2"},
		{"2026-11-30T11:59:59+08:00", "2"}, {"2026-11-30T12:00:00+08:00", "1"},
		{"2026-11-30T14:00:00+08:00", "3"}, {"2026-11-30T18:00:00+08:00", "1"},
		{"2026-11-29T10:00:00+08:00", "1"},
	}
	for _, tc := range cases {
		t.Run(tc.at, func(t *testing.T) {
			got, e := convert(c, dynamicSource(t), localTime(t, tc.at))
			if e != nil {
				t.Fatal(e)
			}
			m := got.Data.Models[0]
			if string(m.Input) != tc.want || !strings.Contains(m.Note, "当前时段报价") || !strings.Contains(m.Note, "09:00:00–12:00:00") {
				t.Fatalf("%+v", m)
			}
		})
	}
}

func TestInvalidScheduleFailsClosed(t *testing.T) {
	for _, raw := range []string{`{}`, `{"timezone":"Local","periods":[]}`, `{"timezone":"Unknown/Zone","periods":[{}]}`,
		`{"timezone":"UTC","periods":[{"start_time":"09:00","end_time":"12:00","multiplier":0}]}`,
		`{"timezone":"UTC","periods":[{"start_time":"12:00","end_time":"09:00","multiplier":2}]}`,
		`{"timezone":"UTC","periods":[{"start_time":"09:00","end_time":"12:00","multiplier":1.001}]}`,
		`{"timezone":"UTC","periods":[{"start_time":"09:00","end_time":"12:00","multiplier":2},{"start_time":"11:00","end_time":"13:00","multiplier":3}]}`,
		`{"timezone":"UTC","unknown":true,"periods":[{"start_time":"09:00","end_time":"12:00","multiplier":2}]}`,
	} {
		if _, e := parseSchedule(json.RawMessage(raw)); e == nil {
			t.Fatal("accepted", raw)
		}
	}
}

func TestScheduleMidnightEnd(t *testing.T) {
	s, e := parseSchedule(json.RawMessage(`{"timezone":"UTC","periods":[{"start_time":"23:00","end_time":"00:00","multiplier":2}]}`))
	if e != nil {
		t.Fatal(e)
	}
	if s.multiplierAt(localTime(t, "2026-11-30T23:59:59Z")).RatString() != "2" || s.multiplierAt(localTime(t, "2026-12-01T00:00:00Z")).RatString() != "1" {
		t.Fatal("midnight boundary")
	}
}

func TestDynamicSnapshotReevaluatesWithoutNetworkOrFreshnessRewrite(t *testing.T) {
	raw, _ := json.Marshal(dynamicSource(t))
	hits := 0
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.Write(raw) }))
	defer ts.Close()
	c := testConfig()
	c.SourceURL = ts.URL + "/api/v1/model-plaza"
	c.Quotes[0].Models = []string{"deepseek-example"}
	dir := t.TempDir()
	s, e := New(c, dir, quiet())
	if e != nil {
		t.Fatal(e)
	}
	s.client = ts.Client()
	fetched := localTime(t, "2026-11-30T08:59:00+08:00")
	now := fetched
	s.now = func() time.Time { return now }
	if e = s.Sync(context.Background()); e != nil {
		t.Fatal(e)
	}
	read := func(s *Service) Response {
		w := request(s)
		if w.Code != 200 {
			t.Fatalf("HTTP %d %s", w.Code, w.Body)
		}
		var out Response
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	before := read(s)
	now = fetched.Add(time.Minute)
	after := read(s)
	if before.Data.Models[0].Input != "1" || after.Data.Models[0].Input != "2" || !after.Data.UpdatedAt.Equal(now) || hits != 1 {
		t.Fatal("boundary price, timestamp or network invariant")
	}
	boundary := now
	now = now.Add(10 * time.Second)
	if !read(s).Data.UpdatedAt.Equal(boundary) {
		t.Fatal("unchanged slot rewrote timestamp")
	}
	s.Close()
	restored, e := New(c, dir, quiet())
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	restored.now = func() time.Time { return now }
	if !reflect.DeepEqual(read(restored), after) {
		t.Fatal("restart lost source schedule")
	}
	now = fetched.Add(MaxStale + time.Second)
	if request(restored).Code != 503 {
		t.Fatal("stale source served")
	}
}

func TestStaticQuotesUnchangedWhenDomesticQuoteAdded(t *testing.T) {
	c := testConfig()
	s := source(t, testSource)
	now := time.Now()
	before, e := convert(c, s, now)
	if e != nil {
		t.Fatal(e)
	}
	extra := s.Data.Groups[0]
	extra.ID = 20
	extra.Models = append([]plazaModel(nil), extra.Models...)
	extra.Models[0].Name = "glm-example"
	s.Data.Groups = append(s.Data.Groups, extra)
	c.Quotes = append(c.Quotes, Quote{GroupID: 20, GroupName: "other", Models: []string{"glm-example"}})
	after, e := convert(c, s, now)
	if e != nil {
		t.Fatal(e)
	}
	if len(after.Data.Models) != 2 || !reflect.DeepEqual(before.Data.Models[0], after.Data.Models[0]) {
		t.Fatal("existing quote altered")
	}
}

func TestMissingDynamicSourceRejectedOnRestore(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = []string{"deepseek-example"}
	dir := t.TempDir()
	s, e := New(c, dir, quiet())
	if e != nil {
		t.Fatal(e)
	}
	r, e := convert(c, dynamicSource(t), time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if e = s.persist(snapshot{Config: c.fingerprint(), Response: r}); e != nil {
		t.Fatal(e)
	}
	s.Close()
	restored, e := New(c, dir, quiet())
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	if request(restored).Code != 503 {
		t.Fatal("dynamic snapshot without source served")
	}
}
