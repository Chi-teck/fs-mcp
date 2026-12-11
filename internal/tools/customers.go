package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

const searchCustomersDescription = "Find customers by email, phone or name. " +
	"Email, first name and last name must match whole values (case does not matter); phone matches part of a number. " +
	"Returns customer IDs for get_customer and search_conversations."

const getCustomerDescription = "Show a customer's profile: emails, phones, company, address, notes. " +
	"Find their conversations with search_conversations and customer_id."

type searchCustomersArgs struct {
	Email     *string `json:"email,omitempty" jsonschema:"Whole email address"`
	Phone     *string `json:"phone,omitempty" jsonschema:"Part of a phone number"`
	FirstName *string `json:"first_name,omitempty" jsonschema:"Whole first name"`
	LastName  *string `json:"last_name,omitempty" jsonschema:"Whole last name"`
	Page      *int    `json:"page,omitempty" jsonschema:"Page, default 1"`
	Limit     *int    `json:"limit,omitempty" jsonschema:"Customers per page, default 25"`
}

type getCustomerArgs struct {
	CustomerID int `json:"customer_id" jsonschema:"Customer"`
}

// searchCustomersSchema returns search_customers' input schema, its argument rules added. The at-least-one rule is
// the handler's.
func searchCustomersSchema() *jsonschema.Schema {
	s := schemaFor[searchCustomersArgs]()
	length(s, "email", 3, 254)
	length(s, "phone", 3, 30)
	length(s, "first_name", 1, 100)
	length(s, "last_name", 1, 100)
	between(s, "page", 1, maxPage)
	between(s, "limit", 1, 100)
	return s
}

// getCustomerSchema returns get_customer's input schema, its argument rules added.
func getCustomerSchema() *jsonschema.Schema {
	s := schemaFor[getCustomerArgs]()
	ids(s, "customer_id")
	return s
}

// searchCustomers finds customers by the filters given, each sent as is, and shows one page of them.
func (h *handlers) searchCustomers(ctx context.Context, a searchCustomersArgs) (string, error) {
	q := url.Values{}
	setQuery(q, "email", a.Email)
	setQuery(q, "phone", a.Phone)
	setQuery(q, "firstName", a.FirstName)
	setQuery(q, "lastName", a.LastName)
	if len(q) == 0 {
		return "", errors.New("At least one of email, phone, first_name and last_name is required.")
	}
	page := valueOr(a.Page, 1)
	q.Set("page", strconv.Itoa(page))
	q.Set("pageSize", strconv.Itoa(valueOr(a.Limit, 25)))

	customers, p, err := freescout.GetPage[freescout.Customer](ctx, h.client, "customers", q, "customers")
	if err != nil {
		return "", restate(err, listNotFound)
	}
	return searchResult("customers", customers, p, page, customerRecord), nil
}

// customerRecord writes a customer as a search shows it; lines without a value are left out.
func customerRecord(b *strings.Builder, c freescout.Customer) {
	field(b, "ID", strconv.Itoa(c.ID))
	field(b, "Name", fullName(c.FirstName, c.LastName))
	field(b, "Company", c.Company)
	field(b, "Emails", contacts(c.Embedded.Emails, false))
	field(b, "Phones", contacts(c.Embedded.Phones, false))
}

// getCustomer shows one customer's profile.
func (h *handlers) getCustomer(ctx context.Context, a getCustomerArgs) (string, error) {
	var c freescout.Customer
	if err := h.client.Get(ctx, "customers/"+strconv.Itoa(a.CustomerID), nil, &c); err != nil {
		// FreeScout answers 403 for a customer that the customer visibility setting hides from a regular user.
		if e, ok := errors.AsType[*freescout.Error](err); ok && (e.Status == http.StatusForbidden || e.Status == http.StatusNotFound) {
			return "", &restated{fmt.Sprintf("Customer %d not found, or not visible to you (%d).", a.CustomerID, e.Status), err}
		}
		return "", err
	}
	var b strings.Builder
	field(&b, "ID", strconv.Itoa(c.ID))
	field(&b, "Name", fullName(c.FirstName, c.LastName))
	field(&b, "Company", c.Company)
	field(&b, "Job title", c.JobTitle)
	field(&b, "Emails", contacts(c.Embedded.Emails, true))
	field(&b, "Phones", contacts(c.Embedded.Phones, true))
	field(&b, "Websites", contacts(c.Embedded.Websites, false))
	field(&b, "Social profiles", contacts(c.Embedded.SocialProfiles, true))
	addr := c.Embedded.Address
	var address []string
	for _, part := range []string{addr.Address, addr.City, addr.State, addr.Zip, addr.Country} {
		if part != "" {
			address = append(address, part)
		}
	}
	field(&b, "Address", strings.Join(address, ", "))
	block(&b, "Notes", c.Notes)
	field(&b, "Created", localTime(c.CreatedAt))
	field(&b, "Updated", localTime(c.UpdatedAt))
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// contacts joins a customer's emails, phones, websites or social profiles with commas, each followed by its type in
// parentheses when withType is set and the API sent one. Empty values are skipped.
func contacts(list []freescout.Contact, withType bool) string {
	var parts []string
	for _, c := range list {
		if c.Value == "" {
			continue
		}
		if withType && c.Type != "" {
			parts = append(parts, c.Value+" ("+c.Type+")")
		} else {
			parts = append(parts, c.Value)
		}
	}
	return strings.Join(parts, ", ")
}
