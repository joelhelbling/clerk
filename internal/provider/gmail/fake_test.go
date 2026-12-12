package gmail

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"
)

// fakeGmail is an in-memory Gmail v1 backend behind an
// http.RoundTripper. It implements the HTTP surface the adapter uses:
// messages list/get/send/modify/delete, drafts CRUD, sendDraft.
//
// It does NOT simulate q filtering: search tests assert the q string
// the adapter sends and let the adapter's post-filtering do the work.
// Pagination (maxResults/pageToken) is simulated as an offset.
type fakeGmail struct {
	mu         sync.Mutex
	messages   map[string]*fakeMessage
	msgOrder   []string
	drafts     map[string]*fakeMessage
	draftOrder []string
	msgSeq     int
	draftSeq   int
	calls      []fakeCall
	// failWith, when nonzero, makes every request return that status.
	failWith int
}

type fakeCall struct {
	method string
	path   string
	query  url.Values
	body   []byte
}

type fakeMessage struct {
	id       string
	threadID string
	date     time.Time
	labels   []string
	rfc822   string
}

func newFakeGmail() *fakeGmail {
	return &fakeGmail{
		messages: map[string]*fakeMessage{},
		drafts:   map[string]*fakeMessage{},
	}
}

// add inserts a message and returns its id.
func (f *fakeGmail) add(from, to, cc, subject, body string, date time.Time, labels ...string) string {
	f.msgSeq++
	id := fmt.Sprintf("m%d", f.msgSeq)
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	if cc != "" {
		b.WriteString("Cc: " + cc + "\r\n")
	}
	b.WriteString("Subject: " + subject + "\r\n")
	b.WriteString("Date: " + date.Format(time.RFC1123) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	f.messages[id] = &fakeMessage{
		id: id, threadID: "t" + id[1:], date: date,
		labels: labels, rfc822: b.String(),
	}
	f.msgOrder = append(f.msgOrder, id)
	return id
}

// callsOn returns the recorded calls with the given method and path.
func (f *fakeGmail) callsOn(method, path string) []fakeCall {
	var out []fakeCall
	for _, c := range f.calls {
		if c.method == method && c.path == path {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeGmail) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	body, _ := io.ReadAll(req.Body)
	path := strings.TrimPrefix(req.URL.Path, "/gmail/v1/users/me/")
	f.calls = append(f.calls, fakeCall{
		method: req.Method,
		path:   path,
		query:  req.URL.Query(),
		body:   body,
	})

	if f.failWith != 0 {
		return apiErrResp(f.failWith, "forced failure for test"), nil
	}

	parts := strings.Split(path, "/")
	switch {
	case req.Method == "GET" && path == "messages":
		return f.list(req.URL.Query()), nil
	case req.Method == "POST" && path == "messages":
		return f.send(body), nil
	case req.Method == "GET" && len(parts) == 2 && parts[0] == "messages":
		return f.getMessage(parts[1], req.URL.Query()), nil
	case req.Method == "DELETE" && len(parts) == 2 && parts[0] == "messages":
		return f.deleteMessage(parts[1]), nil
	case req.Method == "POST" && len(parts) == 3 && parts[0] == "messages" && parts[2] == "modify":
		return f.modify(parts[1], body), nil
	case req.Method == "POST" && len(parts) == 3 && parts[0] == "messages" && parts[2] == "send":
		return f.sendDraft(parts[1]), nil
	case req.Method == "POST" && path == "drafts":
		return f.createDraft(body), nil
	case req.Method == "GET" && path == "drafts":
		return f.listDrafts(), nil
	case req.Method == "PUT" && len(parts) == 2 && parts[0] == "drafts":
		return f.updateDraft(parts[1], body), nil
	case req.Method == "GET" && len(parts) == 2 && parts[0] == "drafts":
		return f.getDraft(parts[1]), nil
	}
	return apiErrResp(404, "fake: no route for "+req.Method+" "+path), nil
}

func (f *fakeGmail) list(q url.Values) *http.Response {
	max := int64(100)
	if v := q.Get("maxResults"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			max = n
		}
	}
	offset := 0
	if v := q.Get("pageToken"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			offset = n
		}
	}
	total := len(f.msgOrder)
	start := offset
	if start > total {
		start = total
	}
	end := start + int(max)
	if end > total {
		end = total
	}
	page := f.msgOrder[start:end]
	messages := make([]*gmailapi.Message, 0, len(page))
	for _, id := range page {
		messages = append(messages, &gmailapi.Message{Id: id, LabelIds: f.messages[id].labels})
	}
	res := &gmailapi.ListMessagesResponse{
		Messages:           messages,
		ResultSizeEstimate: int64(total),
	}
	if end < total {
		res.NextPageToken = strconv.Itoa(end)
	}
	return f.json(res)
}

func (f *fakeGmail) getMessage(id string, q url.Values) *http.Response {
	m, ok := f.messages[id]
	if !ok {
		return apiErrResp(404, "Requested entity was not found.")
	}
	if q.Get("format") == "raw" {
		return f.json(&gmailapi.Message{
			Id: id, ThreadId: m.threadID, LabelIds: m.labels,
			InternalDate: m.date.UnixMilli(),
			Raw:          base64.RawURLEncoding.EncodeToString([]byte(m.rfc822)),
		})
	}
	return f.json(&gmailapi.Message{
		Id: id, ThreadId: m.threadID, LabelIds: m.labels,
		InternalDate: m.date.UnixMilli(),
		Payload:      &gmailapi.MessagePart{Headers: parseHeaders(m.rfc822)},
	})
}

func (f *fakeGmail) send(body []byte) *http.Response {
	var m gmailapi.Message
	if err := json.Unmarshal(body, &m); err != nil || m.Raw == "" {
		return apiErrResp(400, "fake: missing raw message")
	}
	raw, err := decodeGmailRaw(m.Raw)
	if err != nil {
		return apiErrResp(400, "fake: bad raw encoding")
	}
	f.msgSeq++
	id := fmt.Sprintf("m%d", f.msgSeq)
	fm := &fakeMessage{
		id: id, threadID: fmt.Sprintf("t%d", f.msgSeq),
		date: time.Now(), labels: []string{"SENT"}, rfc822: raw,
	}
	f.messages[id] = fm
	f.msgOrder = append(f.msgOrder, id)
	return f.json(&gmailapi.Message{Id: id, ThreadId: fm.threadID})
}

func (f *fakeGmail) modify(id string, body []byte) *http.Response {
	m, ok := f.messages[id]
	if !ok {
		return apiErrResp(404, "Requested entity was not found.")
	}
	var req gmailapi.ModifyMessageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return apiErrResp(400, "fake: bad modify request")
	}
	m.labels = addRemoveLabels(m.labels, req.AddLabelIds, req.RemoveLabelIds)
	return f.json(&gmailapi.Message{Id: id, LabelIds: m.labels})
}

func (f *fakeGmail) deleteMessage(id string) *http.Response {
	if _, ok := f.messages[id]; !ok {
		return apiErrResp(404, "Requested entity was not found.")
	}
	delete(f.messages, id)
	for i, x := range f.msgOrder {
		if x == id {
			f.msgOrder = append(f.msgOrder[:i], f.msgOrder[i+1:]...)
			break
		}
	}
	return f.json(&struct{}{})
}

func (f *fakeGmail) sendDraft(id string) *http.Response {
	d, ok := f.drafts[id]
	if !ok {
		return apiErrResp(404, "Requested entity was not found.")
	}
	f.msgSeq++
	mid := fmt.Sprintf("m%d", f.msgSeq)
	labels := append([]string{}, d.labels...)
	if !containsLabel(labels, "SENT") {
		labels = append(labels, "SENT")
	}
	fm := &fakeMessage{id: mid, threadID: d.threadID, date: d.date, labels: labels, rfc822: d.rfc822}
	f.messages[mid] = fm
	f.msgOrder = append(f.msgOrder, mid)
	delete(f.drafts, id)
	for i, x := range f.draftOrder {
		if x == id {
			f.draftOrder = append(f.draftOrder[:i], f.draftOrder[i+1:]...)
			break
		}
	}
	return f.json(&gmailapi.Message{Id: mid, ThreadId: fm.threadID})
}

func (f *fakeGmail) createDraft(body []byte) *http.Response {
	var d gmailapi.Draft
	if err := json.Unmarshal(body, &d); err != nil || d.Message == nil || d.Message.Raw == "" {
		return apiErrResp(400, "fake: missing draft raw")
	}
	raw, err := decodeGmailRaw(d.Message.Raw)
	if err != nil {
		return apiErrResp(400, "fake: bad raw encoding")
	}
	f.draftSeq++
	id := fmt.Sprintf("d%d", f.draftSeq)
	fm := &fakeMessage{
		id: id, threadID: fmt.Sprintf("t%d", f.draftSeq),
		date: time.Now(), labels: []string{"DRAFT"}, rfc822: raw,
	}
	f.drafts[id] = fm
	f.draftOrder = append(f.draftOrder, id)
	return f.json(&gmailapi.Draft{Id: id, Message: &gmailapi.Message{Raw: d.Message.Raw, ThreadId: fm.threadID}})
}

func (f *fakeGmail) updateDraft(id string, body []byte) *http.Response {
	dm, ok := f.drafts[id]
	if !ok {
		return apiErrResp(404, "Requested entity was not found.")
	}
	var d gmailapi.Draft
	if err := json.Unmarshal(body, &d); err != nil || d.Message == nil || d.Message.Raw == "" {
		return apiErrResp(400, "fake: missing draft raw")
	}
	raw, err := decodeGmailRaw(d.Message.Raw)
	if err != nil {
		return apiErrResp(400, "fake: bad raw encoding")
	}
	dm.rfc822 = raw
	return f.json(&gmailapi.Draft{Id: id, Message: &gmailapi.Message{Raw: d.Message.Raw, ThreadId: dm.threadID}})
}

func (f *fakeGmail) listDrafts() *http.Response {
	drafts := make([]*gmailapi.Draft, 0, len(f.draftOrder))
	for _, id := range f.draftOrder {
		drafts = append(drafts, &gmailapi.Draft{
			Id:      id,
			Message: &gmailapi.Message{Raw: base64.RawURLEncoding.EncodeToString([]byte(f.drafts[id].rfc822))},
		})
	}
	return f.json(&gmailapi.ListDraftsResponse{Drafts: drafts})
}

func (f *fakeGmail) getDraft(id string) *http.Response {
	dm, ok := f.drafts[id]
	if !ok {
		return apiErrResp(404, "Requested entity was not found.")
	}
	return f.json(&gmailapi.Draft{
		Id:      id,
		Message: &gmailapi.Message{Raw: base64.RawURLEncoding.EncodeToString([]byte(dm.rfc822)), ThreadId: dm.threadID},
	})
}

func (f *fakeGmail) json(v any) *http.Response {
	b, _ := json.Marshal(v)
	return &http.Response{
		StatusCode: 200,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

func apiErrResp(code int, msg string) *http.Response {
	b, _ := json.Marshal(&googleapi.Error{Code: code, Message: msg})
	return &http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d error", code),
		Header:     http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
	}
}

// parseHeaders extracts RFC822 headers as Gmail payload headers.
func parseHeaders(rfc822 string) []*gmailapi.MessagePartHeader {
	msg, err := mail.ReadMessage(strings.NewReader(rfc822))
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(msg.Header))
	for name := range msg.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []*gmailapi.MessagePartHeader
	for _, name := range names {
		for _, v := range msg.Header[name] {
			out = append(out, &gmailapi.MessagePartHeader{Name: name, Value: v})
		}
	}
	return out
}

func addRemoveLabels(labels, add, remove []string) []string {
	out := labels
	for _, l := range remove {
		out = removeLabel(out, l)
	}
	for _, l := range add {
		if !containsLabel(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func removeLabel(labels []string, l string) []string {
	out := labels[:0]
	for _, x := range labels {
		if x != l {
			out = append(out, x)
		}
	}
	return out
}

func containsLabel(labels []string, l string) bool {
	for _, x := range labels {
		if x == l {
			return true
		}
	}
	return false
}

func decodeGmailRaw(raw string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
