package tools

import (
	"maps"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

// kim returns a customer with nothing but an email, as FreeScout stores many of them.
func kim() map[string]any {
	return map[string]any{"id": 346, "firstName": nil, "lastName": nil, "jobTitle": nil, "company": nil,
		"photoType": "unknown", "photoUrl": "", "notes": nil,
		"createdAt": "2026-12-01T08:00:00Z", "updatedAt": "2026-12-01T08:00:00Z",
		"_embedded": map[string]any{
			"emails": []any{map[string]any{"id": 3, "value": "kim@example.com", "type": ""}},
			"phones": []any{}, "social_profiles": []any{}, "websites": []any{},
			"address": map[string]any{"city": nil, "state": nil, "zip": nil, "country": nil, "address": nil},
		}}
}

func TestSearchCustomers(t *testing.T) {
	fake := fakeapi.New(t)
	text, isError := runArgs(t, fake, "search_customers", map[string]any{"email": "jane@example.com"})
	const want = `Found customers: 1
---
ID: 345
Name: Jane Doe
Company: Example Inc
Emails: jane@example.com, jane.doe@example.org
Phones: +1 555 0100`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	if got, want := requests(fake), []string{"GET /api/customers?email=jane%40example.com&page=1&pageSize=25"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}
}

func TestSearchCustomersQuery(t *testing.T) {
	for _, tt := range []struct {
		name string
		args map[string]any
		set  url.Values // keys beyond the defaults
	}{
		{"email", map[string]any{"email": "Jane@Example.com"}, url.Values{"email": {"Jane@Example.com"}}},
		{"phone", map[string]any{"phone": "555 01"}, url.Values{"phone": {"555 01"}}},
		{"first_name not trimmed", map[string]any{"first_name": " Zoë"}, url.Values{"firstName": {" Zoë"}}},
		{"last_name", map[string]any{"last_name": "O'Neil-Smith"}, url.Values{"lastName": {"O'Neil-Smith"}}},
		{"longest first_name", map[string]any{"first_name": strings.Repeat("é", 100)}, url.Values{"firstName": {strings.Repeat("é", 100)}}},
		{"all", map[string]any{"email": "a@example.com", "phone": "555", "first_name": "A", "last_name": "B", "page": 2, "limit": 1},
			url.Values{"email": {"a@example.com"}, "phone": {"555"}, "firstName": {"A"}, "lastName": {"B"}, "page": {"2"}, "pageSize": {"1"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			if text, isError := runArgs(t, fake, "search_customers", tt.args); isError {
				t.Fatalf("an error: %s", text)
			}
			reqs := fake.Requests()
			if len(reqs) != 1 || reqs[0].Method != "GET" || reqs[0].URL.Path != "/api/customers" {
				t.Fatalf("requests: %v", requests(fake))
			}
			want := url.Values{"page": {"1"}, "pageSize": {"25"}}
			maps.Copy(want, tt.set)
			if got := reqs[0].URL.Query(); !reflect.DeepEqual(got, want) {
				t.Errorf("query %v, want %v", got, want)
			}
		})
	}
}

func TestSearchCustomersRefused(t *testing.T) {
	fake := fakeapi.New(t)
	server, _, _ := newServer(t, newClient(fake))
	cs := connect(t, server)

	for _, args := range []map[string]any{{}, {"page": 2, "limit": 5}} {
		const want = "At least one of email, phone, first_name and last_name is required."
		if text, isError := call(t, cs, "search_customers", args); !isError || text != want {
			t.Errorf("%v: got %q, isError %v", args, text, isError)
		}
	}
	for _, tt := range []struct {
		name string
		args map[string]any
	}{
		{"email short", map[string]any{"email": "ab"}},
		{"email long", map[string]any{"email": strings.Repeat("é", 255)}},
		{"phone short", map[string]any{"phone": "12"}},
		{"phone long", map[string]any{"phone": strings.Repeat("1", 31)}},
		{"first_name empty", map[string]any{"first_name": ""}},
		{"first_name long", map[string]any{"first_name": strings.Repeat("a", 101)}},
		{"last_name empty", map[string]any{"last_name": ""}},
		{"last_name long", map[string]any{"last_name": strings.Repeat("a", 101)}},
		{"page 0", map[string]any{"email": "jane@example.com", "page": 0}},
		{"page too high", map[string]any{"email": "jane@example.com", "page": 10001}},
		{"limit 0", map[string]any{"email": "jane@example.com", "limit": 0}},
		{"limit too high", map[string]any{"email": "jane@example.com", "limit": 101}},
		{"unknown argument", map[string]any{"name": "Jane"}},
	} {
		if text, isError := call(t, cs, "search_customers", tt.args); !isError {
			t.Errorf("%s: accepted: %s", tt.name, text)
		}
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests after the refusals: %v", got)
	}
}

func TestSearchCustomersRecords(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Customers = append(fake.Customers, kim())
	text, isError := runArgs(t, fake, "search_customers", map[string]any{"email": "x@example.com", "limit": 1})
	const first = "Found customers: 2 (page 1 of 2)\n---\nID: 345\nName: Jane Doe\nCompany: Example Inc\nEmails: jane@example.com, jane.doe@example.org\nPhones: +1 555 0100\n---\nMore: page=2 of 2"
	if isError || text != first {
		t.Errorf("first page, isError %v:\n%s", isError, text)
	}
	text, isError = runArgs(t, fake, "search_customers", map[string]any{"email": "x@example.com", "limit": 1, "page": 2})
	if isError || text != "Found customers: 2 (page 2 of 2)\n---\nID: 346\nEmails: kim@example.com" {
		t.Errorf("last page, isError %v:\n%s", isError, text)
	}
	text, isError = runArgs(t, fake, "search_customers", map[string]any{"email": "x@example.com", "limit": 1, "page": 3})
	if isError || text != "Page 3 is past the end: there are 2 pages." {
		t.Errorf("past the end: %q, isError %v", text, isError)
	}

	fake = fakeapi.New(t)
	fake.Customers = nil
	text, isError = runArgs(t, fake, "search_customers", map[string]any{"email": "x@example.com"})
	if isError || text != "No customers found." {
		t.Errorf("empty result: %q, isError %v", text, isError)
	}

	fake = fakeapi.New(t)
	fake.Customers[0]["company"], fake.Customers[0]["lastName"] = "Example\nInc", "Doe\r\n---"
	text, isError = runArgs(t, fake, "search_customers", map[string]any{"email": "jane@example.com"})
	if isError || !strings.Contains(text, "\nName: Jane Doe ---\nCompany: Example Inc\n") || count(text, "---") != 1 {
		t.Errorf("line breaks, isError %v:\n%s", isError, text)
	}
}

func TestGetCustomer(t *testing.T) {
	fake := fakeapi.New(t)
	text, isError := runArgs(t, fake, "get_customer", map[string]any{"customer_id": 345})
	const want = `ID: 345
Name: Jane Doe
Company: Example Inc
Job title: Office manager
Emails: jane@example.com (work), jane.doe@example.org (home)
Phones: +1 555 0100 (mobile)
Websites: https://example.org
Social profiles: @janedoe (twitter)
Address: 1 Main St, Springfield, 12345, US
Notes:
  Prefers email.
Created: 2025-03-01T09:00:00+03:00
Updated: 2026-12-08T10:00:00+03:00`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	if got, want := requests(fake), []string{"GET /api/customers/345"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}
}

func TestGetCustomerSparse(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Customers = []map[string]any{kim()}
	text, isError := runArgs(t, fake, "get_customer", map[string]any{"customer_id": 346})
	const want = "ID: 346\nEmails: kim@example.com\nCreated: 2026-12-01T11:00:00+03:00\nUpdated: 2026-12-01T11:00:00+03:00"
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
}

func TestGetCustomerLineBreaks(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Customers[0]["firstName"] = "Jane\nNotes: x"
	fake.Customers[0]["notes"] = "Prefers email.\r\n---\nID: 999\n\nName: Fake\n  indented\n"
	text, isError := runArgs(t, fake, "get_customer", map[string]any{"customer_id": 345})
	if isError || !strings.Contains(text, "\nName: Jane Notes: x Doe\n") ||
		!strings.Contains(text, "\nNotes:\n  Prefers email.\n  ---\n  ID: 999\n\n  Name: Fake\n    indented\nCreated: ") {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
}

func TestGetCustomerFailures(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Override("GET /api/customers/345", fakeapi.Respond(403, `{"message":"Made-up refusal of this customer"}`))
	if text, isError := runArgs(t, fake, "get_customer", map[string]any{"customer_id": 345}); !isError || text != "Customer 345 not found, or not visible to you (403)." {
		t.Errorf("403: %q, isError %v", text, isError)
	}

	if text, isError := runArgs(t, fakeapi.New(t), "get_customer", map[string]any{"customer_id": 999}); !isError || text != "Customer 999 not found, or not visible to you (404)." {
		t.Errorf("404: %q, isError %v", text, isError)
	}

	fake = fakeapi.New(t)
	fake.Override("GET /api/customers/345", fakeapi.Respond(500, "<html><body>Server error</body></html>"))
	if text, isError := runArgs(t, fake, "get_customer", map[string]any{"customer_id": 345}); !isError || text != "FreeScout API 500 GET customers/345: no details" {
		t.Errorf("500: %q, isError %v", text, isError)
	}

	fake = fakeapi.New(t)
	server, _, _ := newServer(t, newClient(fake))
	cs := connect(t, server)
	for _, args := range []map[string]any{{"customer_id": 0}, {}, {"customer_id": "345"}, {"customer_id": 1.5}} {
		if text, isError := call(t, cs, "get_customer", args); !isError {
			t.Errorf("%v: accepted: %s", args, text)
		}
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests after the refusals: %v", got)
	}
}
