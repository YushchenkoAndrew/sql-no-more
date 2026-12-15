package components

import (
	"reflect"
	"testing"

	"github.com/jorgerojas26/lazysql/drivers"
)

var referencingTablesHeader = drivers.ReferencingTablesHeader

func TestBuildReferencingEntries(t *testing.T) {
	testCases := []struct {
		name     string
		rows     [][]string
		expected []referencingTableEntry
	}{
		{
			name:     "no rows",
			rows:     [][]string{referencingTablesHeader},
			expected: nil,
		},
		{
			name: "single column foreign keys",
			rows: [][]string{
				referencingTablesHeader,
				{"LookupList_organizationId_fkey", "public", "LookupList", "organizationId", "id"},
				{"Role_organizationId_fkey", "public", "Role", "organizationId", "id"},
			},
			expected: []referencingTableEntry{
				{Schema: "public", Table: "LookupList", Column: "organizationId", ReferencedColumn: "id"},
				{Schema: "public", Table: "Role", Column: "organizationId", ReferencedColumn: "id"},
			},
		},
		{
			name: "a composite foreign key is one entry with all of its columns",
			rows: [][]string{
				referencingTablesHeader,
				{"composite_fkey", "public", "Membership", "organizationId", "id"},
				{"composite_fkey", "public", "Membership", "tenantId", "tenantId"},
				{"Role_organizationId_fkey", "public", "Role", "organizationId", "id"},
			},
			expected: []referencingTableEntry{
				{
					Schema: "public", Table: "Membership", Column: "organizationId", ReferencedColumn: "id",
					Composite: []foreignKeyColumnPair{{Column: "organizationId", ReferencedColumn: "id"}, {Column: "tenantId", ReferencedColumn: "tenantId"}},
				},
				{Schema: "public", Table: "Role", Column: "organizationId", ReferencedColumn: "id"},
			},
		},
		{
			name: "same constraint name in different tables is not composite",
			rows: [][]string{
				referencingTablesHeader,
				{"fk_org", "public", "Role", "organizationId", "id"},
				{"fk_org", "public", "Category", "organizationId", "id"},
			},
			expected: []referencingTableEntry{
				{Schema: "public", Table: "Role", Column: "organizationId", ReferencedColumn: "id"},
				{Schema: "public", Table: "Category", Column: "organizationId", ReferencedColumn: "id"},
			},
		},
		{
			name: "incomplete rows are skipped",
			rows: [][]string{
				referencingTablesHeader,
				{"short_row", "public", "Role"},
				{"missing_column", "public", "Role", "", "id"},
				{"missing_referenced_column", "public", "Role", "organizationId", ""},
				{"ok", "public", "Role", "organizationId", "id"},
			},
			expected: []referencingTableEntry{
				{Schema: "public", Table: "Role", Column: "organizationId", ReferencedColumn: "id"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			entries := buildReferencingEntries(tc.rows)

			if !reflect.DeepEqual(entries, tc.expected) {
				t.Errorf("buildReferencingEntries returned %v, expected %v", entries, tc.expected)
			}
		})
	}
}

func TestBuildReferencingEntriesCompositeKeys(t *testing.T) {
	rows := [][]string{
		referencingTablesHeader,
		{"fk_loc", "public", "orders", "country", "country_code"},
		{"fk_user", "public", "orders", "user_id", "id"},
		{"fk_loc", "public", "orders", "city", "city_code"},
		{"fk_loc", "public", "orders", "zone", "zone_code"},
		{"fk_loc", "public", "shipments", "country", "country_code"}, // the same name on another table
	}

	got := buildReferencingEntries(rows)

	want := []referencingTableEntry{
		{
			Schema: "public", Table: "orders", Column: "country", ReferencedColumn: "country_code",
			Composite: []foreignKeyColumnPair{
				{Column: "country", ReferencedColumn: "country_code"},
				{Column: "city", ReferencedColumn: "city_code"},
				{Column: "zone", ReferencedColumn: "zone_code"},
			},
		},
		{Schema: "public", Table: "orders", Column: "user_id", ReferencedColumn: "id"},
		{Schema: "public", Table: "shipments", Column: "country", ReferencedColumn: "country_code"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	if label := got[0].columnsLabel(); label != "(country, city, zone)  →  (country_code, city_code, zone_code)" {
		t.Errorf("label = %q", label)
	}
}
