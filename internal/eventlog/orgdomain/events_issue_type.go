package orgdomain

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Issue types (card 090) belong to an organisation, not to its issues: its
// owners create, change and delete them, and an issue in one of its
// repositories may carry one of the enabled ones (cards 091 and 092). A user
// account has none: GitHub answers its list 403 (captured, issues-rest).
//
// A new organisation has GitHub's defaults (DefaultIssueTypes), made with
// it: their IDs are children of OrgCreated's sequence, so they need no event
// of their own and take no sequence number (as a repository's default
// labels, prproj's default_labels). A created type's ID is the first child of
// its own event's sequence (IssueTypeID), so ordering by ID is creation
// order across the defaults and the created ones.
//
// IssueTypeUpdated and IssueTypeDeleted name a type by its ID, as both
// APIs do (REST's path, GraphQL's node ID), not by its name: a rename
// between a handler's read and its append must not send the write to
// another type that took the old name, and the issue domain (card 091)
// clears a deleted type from its issues by the event's ID, after orgproj's
// row has gone. Names are unique in an organisation regardless of case
// (believed: GitHub's docs on managing issue types say nothing of case;
// labels' rule).
//
// What a type's deletion does to the issues that carry it is the issue
// domain's rule (believed, from GitHub's docs: "the issue type will be
// removed from all issues"): the issue's type becomes none, and nothing else
// changes. Card 091 applies it from IssueTypeDeleted; disabling a type
// leaves it on the issues that carry it (believed).

// Event types for issue types.
const (
	TypeIssueTypeCreated eventlog.Type = "issue_type_created"
	TypeIssueTypeUpdated eventlog.Type = "issue_type_updated"
	TypeIssueTypeDeleted eventlog.Type = "issue_type_deleted"
)

func issueTypePayloads() []eventlog.Payload {
	return []eventlog.Payload{IssueTypeCreated{}, IssueTypeUpdated{}, IssueTypeDeleted{}}
}

// IssueTypeColor is an issue type's colour, in lower case as REST spells it
// (GraphQL's IssueTypeColor in upper case).
type IssueTypeColor string

// The colours GitHub offers (both APIs' enums).
const (
	IssueTypeGray   IssueTypeColor = "gray"
	IssueTypeBlue   IssueTypeColor = "blue"
	IssueTypeGreen  IssueTypeColor = "green"
	IssueTypeYellow IssueTypeColor = "yellow"
	IssueTypeOrange IssueTypeColor = "orange"
	IssueTypeRed    IssueTypeColor = "red"
	IssueTypePink   IssueTypeColor = "pink"
	IssueTypePurple IssueTypeColor = "purple"
)

// DefaultIssueTypeColor is the colour of a type created without one
// (believed: GitHub's issue type form starts on gray; no capture created a
// type without a colour).
const DefaultIssueTypeColor = IssueTypeGray

// Valid reports whether c is one of GitHub's colours.
func (c IssueTypeColor) Valid() bool {
	switch c {
	case IssueTypeGray, IssueTypeBlue, IssueTypeGreen, IssueTypeYellow, IssueTypeOrange, IssueTypeRed, IssueTypePink, IssueTypePurple:
		return true
	}
	return false
}

// MaxIssueTypeName is the longest name a type may have (believed: GitHub's
// form limits it to 50 characters; not captured).
const MaxIssueTypeName = 50

// IssueTypeDefault is one of the types GitHub gives a new organisation.
type IssueTypeDefault struct {
	Name, Description string
	Color             IssueTypeColor
}

// DefaultIssueTypes are a new organisation's types, in the order GitHub
// makes them (captured: issues-rest, the lab organisation's three, made two
// seconds after it and listed in this order, all enabled).
func DefaultIssueTypes() []IssueTypeDefault {
	return []IssueTypeDefault{
		{"Task", "A specific piece of work", IssueTypeYellow},
		{"Bug", "An unexpected problem or behavior", IssueTypeRed},
		{"Feature", "A request, idea, or new functionality", IssueTypeBlue},
	}
}

// IssueTypeID is the database ID of the type an IssueTypeCreated with
// sequence seq creates.
func IssueTypeID(seq int64) int64 { return ids.Child(seq, 1) }

// DefaultIssueTypeID is the database ID of the i'th (from 0) of an
// organisation's default types, the organisation created at sequence seq.
func DefaultIssueTypeID(orgSeq int64, i int) int64 { return ids.Child(orgSeq, i+1) }

// issueType is an organisation's issue type, as the domain's rules read it.
type issueType struct {
	id      int64
	org     string // the organisation's lowercase login
	name    string
	enabled bool
}

// addDefaultIssueTypes gives a new organisation, created at seq, its
// defaults (OrgCreated's apply).
func (d *Domain) addDefaultIssueTypes(login string, seq int64) {
	for i, t := range DefaultIssueTypes() {
		id := DefaultIssueTypeID(seq, i)
		d.issueTypes[id] = &issueType{id: id, org: fold(login), name: t.Name, enabled: true}
	}
}

// IssueTypeCreated is an organisation's owner creating an issue type. The
// name is not empty, at most MaxIssueTypeName characters and not taken in
// the organisation (in any case); the colour, if set, is one of GitHub's
// (DefaultIssueTypeColor if empty). An empty description is none.
type IssueTypeCreated struct {
	Org         string         `json:"org"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Color       IssueTypeColor `json:"color,omitempty"`
	Enabled     bool           `json:"enabled"`
}

// EventType implements eventlog.Payload.
func (IssueTypeCreated) EventType() eventlog.Type { return TypeIssueTypeCreated }

// ColorOrDefault is the type's colour.
func (p IssueTypeCreated) ColorOrDefault() IssueTypeColor {
	if p.Color == "" {
		return DefaultIssueTypeColor
	}
	return p.Color
}

func (p IssueTypeCreated) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	if err := d.checkIssueTypeName(o.login, p.Name, 0); err != nil {
		return err
	}
	if !p.ColorOrDefault().Valid() {
		return fmt.Errorf("%w: issue type colour %q", eventlog.ErrInvalid, p.Color)
	}
	return nil
}

func (p IssueTypeCreated) apply(d *Domain, ev eventlog.Event) {
	id := IssueTypeID(ev.Seq)
	d.issueTypes[id] = &issueType{id: id, org: fold(p.Org), name: p.Name, enabled: p.Enabled}
}

// IssueTypeUpdated is an owner changing the organisation's type with that
// ID. Only the fields set change; a Description set to "" removes it. The name
// and colour follow IssueTypeCreated's rules. updated_at moves even when
// nothing does (captured: issues-rest's PUT moved it; believed for a PUT
// that changes nothing).
type IssueTypeUpdated struct {
	Org         string          `json:"org"`
	ID          int64           `json:"id"` // the type's database ID
	Name        *string         `json:"name,omitempty"`
	Description *string         `json:"description,omitempty"`
	Color       *IssueTypeColor `json:"color,omitempty"`
	Enabled     *bool           `json:"enabled,omitempty"`
}

// EventType implements eventlog.Payload.
func (IssueTypeUpdated) EventType() eventlog.Type { return TypeIssueTypeUpdated }

func (p IssueTypeUpdated) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	t, err := d.issueTypeByID(o.login, p.ID)
	if err != nil {
		return err
	}
	if p.Name != nil {
		if err := d.checkIssueTypeName(o.login, *p.Name, t.id); err != nil {
			return err
		}
	}
	if p.Color != nil && !p.Color.Valid() {
		return fmt.Errorf("%w: issue type colour %q", eventlog.ErrInvalid, *p.Color)
	}
	return nil
}

func (p IssueTypeUpdated) apply(d *Domain, _ eventlog.Event) {
	t, err := d.issueTypeByID(p.Org, p.ID)
	if err != nil {
		return
	}
	if p.Name != nil {
		t.name = *p.Name
	}
	if p.Enabled != nil {
		t.enabled = *p.Enabled
	}
}

// IssueTypeDeleted is an owner deleting the organisation's type with that
// ID. The issues that carry it lose it (the issue domain's rule, card 091,
// keyed on this ID).
type IssueTypeDeleted struct {
	Org string `json:"org"`
	ID  int64  `json:"id"` // the type's database ID
}

// EventType implements eventlog.Payload.
func (IssueTypeDeleted) EventType() eventlog.Type { return TypeIssueTypeDeleted }

func (p IssueTypeDeleted) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOwner(p.Org, ev)
	if err != nil {
		return err
	}
	_, err = d.issueTypeByID(o.login, p.ID)
	return err
}

func (p IssueTypeDeleted) apply(d *Domain, _ eventlog.Event) {
	if t, err := d.issueTypeByID(p.Org, p.ID); err == nil {
		delete(d.issueTypes, t.id)
	}
}

// checkIssueTypeName is the rule for a type's new name in an organisation:
// not empty (nor only spaces), at most MaxIssueTypeName characters, and no
// other type's (self, the type being renamed, aside).
func (d *Domain) checkIssueTypeName(org, name string, self int64) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: an issue type's name is empty", eventlog.ErrInvalid)
	}
	if n := len([]rune(name)); n > MaxIssueTypeName {
		return fmt.Errorf("%w: issue type name %q is %d characters (at most %d)", eventlog.ErrInvalid, name, n, MaxIssueTypeName)
	}
	if t, err := d.issueType(org, name); err == nil && t.id != self {
		return fmt.Errorf("%w: %s already has an issue type %q", eventlog.ErrExists, org, t.name)
	}
	return nil
}

// issueType is the organisation's type of that name, in any case.
func (d *Domain) issueType(org, name string) (*issueType, error) {
	for _, t := range d.sortedIssueTypes(org) {
		if fold(t.name) == fold(name) {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%w: %s has no issue type %q", eventlog.ErrReference, org, name)
}

// issueTypeByID is the organisation's type with that ID: another
// organisation's is none.
func (d *Domain) issueTypeByID(org string, id int64) (*issueType, error) {
	if t, ok := d.issueTypes[id]; ok && t.org == fold(org) {
		return t, nil
	}
	return nil, fmt.Errorf("%w: %s has no issue type %d", eventlog.ErrReference, org, id)
}

// sortedIssueTypes are the organisation's types, by ID (creation order), so
// nothing depends on map order.
func (d *Domain) sortedIssueTypes(org string) []*issueType {
	var out []*issueType
	for _, t := range d.issueTypes {
		if t.org == fold(org) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b *issueType) int { return cmp.Compare(a.id, b.id) })
	return out
}

// IssueTypeInfo is what the issue domain needs to know about a type.
type IssueTypeInfo struct {
	ID      int64
	Name    string // as the type spells it
	Enabled bool
}

// HasIssueType reports whether the issue type with that ID still exists
// (not deleted). The issue domain reads an issue's type through it, since it
// doesn't see issue_type_deleted (review fixes for 091).
func (d *Domain) HasIssueType(id int64) bool { return d.issueTypes[id] != nil }

// IssueType is the organisation owner's type of that name (in any case),
// and false if it has none: a user, who has no types, never has one. Cards
// 091 and 092 give an issue a type through it: an issue's type must be one
// of its repository owner's enabled types (believed: GitHub's docs on
// adding a type to an issue offer only enabled ones).
func (d *Domain) IssueType(owner, name string) (IssueTypeInfo, bool) {
	t, err := d.issueType(owner, name)
	if err != nil {
		return IssueTypeInfo{}, false
	}
	return IssueTypeInfo{ID: t.id, Name: t.name, Enabled: t.enabled}, true
}
