package freescout

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"testing"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

// manyUsers returns n made-up users with the IDs 101 to 100+n.
func manyUsers(n int) []map[string]any {
	users := make([]map[string]any, n)
	for i := range users {
		id := 101 + i
		users[i] = map[string]any{"id": id, "firstName": "User", "lastName": fmt.Sprint(id), "email": fmt.Sprintf("user%d@example.com", id)}
	}
	return users
}

func TestMe(t *testing.T) {
	fake := fakeapi.New(t)
	me, err := newClient(fake).Me(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if me.ID != 7 || me.FirstName != "Alex" || me.LastName != "Rivera" || me.Email != "alex@example.com" || me.Role != "user" {
		t.Errorf("got %+v", me)
	}
	if me.JobTitle == nil || *me.JobTitle != "Support agent" || me.Available == nil || !*me.Available {
		t.Errorf("job title or availability missing or wrong: %+v", me)
	}

	fake = fakeapi.New(t)
	fake.Override("GET /api/users/me", fakeapi.Respond(200, `{"firstName":"A"}`))
	_, err = newClient(fake).Me(t.Context())
	wantFailure(t, err, 200, "FreeScout API 200 GET users/me: the response is not the expected JSON")
}

func TestCreateThread(t *testing.T) {
	fake := fakeapi.New(t)
	c := newClient(fake)
	created, err := c.CreateThread(t.Context(), 1042, NewThread{Type: "note", Text: "Hi", User: 7})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != fakeapi.NewThreadID || !reflect.DeepEqual(created.To, Emails{"jane@example.com"}) {
		t.Errorf("got %+v", created)
	}
	if r := lastRequest(t, fake); r.Method != "POST" || r.URL.Path != "/api/conversations/1042/threads" || string(r.Body) != `{"type":"note","text":"Hi","user":7}` {
		t.Errorf("got %s %s %s", r.Method, r.URL.Path, r.Body)
	}

	draft := NewThread{Type: "message", State: "draft", Text: "Hi", User: 7, Status: "closed", CC: []string{"fox@example.com"}}
	if _, err := c.CreateThread(t.Context(), 1042, draft); err != nil {
		t.Fatal(err)
	}
	const want = `{"type":"message","state":"draft","text":"Hi","user":7,"status":"closed","cc":["fox@example.com"]}`
	if body := string(lastRequest(t, fake).Body); body != want {
		t.Errorf("body = %s, want %s", body, want)
	}

	withFile := NewThread{Type: "message", Text: "Hi", User: 7, Attachments: []NewAttachment{{FileName: "a.txt", MimeType: "text/plain", Data: []byte("Hi")}}}
	if _, err := c.CreateThread(t.Context(), 1042, withFile); err != nil {
		t.Fatal(err)
	}
	const wantFile = `{"type":"message","text":"Hi","user":7,"attachments":[{"fileName":"a.txt","mimeType":"text/plain","data":"SGk="}]}`
	if body := string(lastRequest(t, fake).Body); body != wantFile {
		t.Errorf("body = %s, want %s", body, wantFile)
	}

	fake = fakeapi.New(t)
	fake.Override("POST /api/conversations/1042/threads", fakeapi.Respond(201, `{"type":"note"}`))
	_, err = newClient(fake).CreateThread(t.Context(), 1042, NewThread{Type: "note", Text: "Hi", User: 7})
	wantFailure(t, err, 201, "FreeScout API 201 POST conversations/1042/threads: the response is not the expected JSON")
}

func TestGetPage(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Users = manyUsers(5)
	c := newClient(fake)
	ctx := t.Context()

	users, page, err := GetPage[User](ctx, c, "users", url.Values{"page": {"2"}, "pageSize": {"2"}}, "users")
	if err != nil {
		t.Fatal(err)
	}
	if ids := []int{users[0].ID, users[1].ID}; len(users) != 2 || !reflect.DeepEqual(ids, []int{103, 104}) {
		t.Errorf("got %+v", users)
	}
	if want := (Page{TotalElements: 5, TotalPages: 3}); page != want {
		t.Errorf("got %+v, want %+v", page, want)
	}

	users, page, err = GetPage[User](ctx, c, "users", url.Values{"page": {"9"}, "pageSize": {"2"}}, "users")
	if err != nil || len(users) != 0 || page != (Page{TotalElements: 5, TotalPages: 3}) {
		t.Errorf("past the end: %+v, %+v, %v", users, page, err)
	}

	fake.Override("GET /api/other", fakeapi.Respond(200, `{"_embedded":{},"page":{"totalElements":0,"totalPages":1}}`))
	_, _, err = GetPage[User](ctx, c, "other", nil, "users")
	wantFailure(t, err, 200, "FreeScout API 200 GET other: the response is not the expected JSON")
}

func TestGetAll(t *testing.T) {
	for _, tt := range []struct {
		users, requests int
	}{{250, 3}, {300, 3}, {3, 1}, {0, 1}} {
		t.Run(fmt.Sprint(tt.users), func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.Users = manyUsers(tt.users)
			query := url.Values{"extra": {"kept"}}
			users, err := GetAll[User](t.Context(), newClient(fake), "users", query, "users")
			if err != nil {
				t.Fatal(err)
			}
			if len(users) != tt.users {
				t.Fatalf("got %d users, want %d", len(users), tt.users)
			}
			for i, u := range users {
				if u.ID != 101+i {
					t.Fatalf("user %d has ID %d", i+1, u.ID)
				}
			}
			requests := fake.Requests()
			if len(requests) != tt.requests {
				t.Fatalf("got %d requests, want %d", len(requests), tt.requests)
			}
			for i, r := range requests {
				q := r.URL.Query()
				if q.Get("page") != fmt.Sprint(i+1) || q.Get("pageSize") != "100" || q.Get("extra") != "kept" {
					t.Errorf("request %d: %s", i+1, r.URL.RawQuery)
				}
			}
			if !reflect.DeepEqual(query, url.Values{"extra": {"kept"}}) {
				t.Errorf("the caller's query changed: %v", query)
			}
		})
	}
}

func TestEmails(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want Emails
	}{
		{`["a@example.com","b@example.com"]`, Emails{"a@example.com", "b@example.com"}},
		{`[]`, Emails{}},
		{`null`, nil},
		{`{"0":"a","2":"b","10":"c"}`, Emails{"a", "b", "c"}},
		{`{}`, nil},
	} {
		var got Emails
		if err := json.Unmarshal([]byte(tt.in), &got); err != nil {
			t.Errorf("%s: %v", tt.in, err)
		} else if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %#v, want %#v", tt.in, got, tt.want)
		}
	}
	for _, in := range []string{`1`, `[1]`, `{"x":"a"}`, `"a"`} {
		var got Emails
		if err := json.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s: no error, got %#v", in, got)
		}
	}

	var c struct{ CC, BCC Emails }
	if err := json.Unmarshal([]byte(`{"CC":{"1":"b@example.com","0":"a@example.com"},"BCC":null}`), &c); err != nil || !reflect.DeepEqual(c.CC, Emails{"a@example.com", "b@example.com"}) || c.BCC != nil {
		t.Errorf("in a struct: %#v, %v", c, err)
	}
}
