// Package ccpavendors is the CCPA/CPRA vendor register for Laravel for Go: the service
// providers, contractors and third parties you disclose personal information to, the contract
// terms each role requires (Cal. Civ. Code §1798.100(d); CCPA Regulations §§7050, 7051 and
// 7053), periodic reviews and offboarding. Issues tells what each vendor still owes.
package ccpavendors

import (
	"context"
	"encoding/json"
	"flag"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Role is who receives the personal information.
type Role string

const (
	// ServiceProvider processes personal information on your behalf for a business purpose
	// (§1798.140(ag)).
	ServiceProvider Role = "service_provider"
	// Contractor receives personal information for a business purpose under a written contract
	// (§1798.140(j)).
	Contractor Role = "contractor"
	// ThirdParty is anyone else you sell or share personal information with (§1798.140(ai)).
	ThirdParty Role = "third_party"
)

// Risk sets how often the vendor is reviewed.
type Risk string

const (
	Low    Risk = "low"
	Medium Risk = "medium"
	High   Risk = "high"
)

// Issue is a gap to fix.
type Issue string

const (
	AgreementMissing    Issue = "agreement_missing"
	AgreementExpired    Issue = "agreement_expired"
	AgreementIncomplete Issue = "agreement_incomplete"
	ReviewDue           Issue = "review_due"
	DataReturnPending   Issue = "data_return_pending"
)

var descriptions = map[Issue]string{
	AgreementMissing:    "No signed contract",
	AgreementExpired:    "The contract has expired",
	AgreementIncomplete: "The contract misses required terms",
	ReviewDue:           "Periodic review is due",
	DataReturnPending:   "Relationship ended, data deletion or return not confirmed",
}

// Description is the issue in words.
func (i Issue) Description() string { return descriptions[i] }

// Vendor is someone you disclose personal information to.
type Vendor struct {
	ID       int64
	Name     string
	Role     Role
	Services *string
	// BusinessPurpose is the specific purpose the contract limits the use to.
	BusinessPurpose *string
	DataCategories  *db.JSON[[]string]
	// Risk is medium when empty.
	Risk         Risk
	DpaSignedAt  *date.Date
	DpaExpiresAt *date.Date
	// DpaChecklist is term key => ticked.
	DpaChecklist   *db.JSON[map[string]bool]
	Contact        *string
	ReviewedAt     *time.Time
	TerminatedAt   *time.Time
	DataReturnedAt *time.Time
	Notes          *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Vendor) TableName() string { return "ccpa_vendors" }

// Creating fills the default of the table.
func (v *Vendor) Creating(context.Context) error {
	if v.Risk == "" {
		v.Risk = Medium
	}
	return nil
}

// ChecklistItem is a term the contract must contain.
type ChecklistItem struct{ Key, Text string }

// Config is the contract terms per role and the review intervals.
type Config struct {
	// ServiceProviderChecklist: §1798.100(d); CCPA Regulations §7051(a).
	ServiceProviderChecklist []ChecklistItem
	// ContractorChecklist is added to the service provider terms (§1798.140(j)(1)(B)).
	ContractorChecklist []ChecklistItem
	// ThirdPartyChecklist: CCPA Regulations §7053.
	ThirdPartyChecklist []ChecklistItem
	// ReviewMonths between reviews, per risk tier (12 when missing).
	ReviewMonths map[Risk]int
}

// DefaultConfig is the statutory terms and reviews every 36/24/12 months.
func DefaultConfig() Config {
	return Config{
		ServiceProviderChecklist: []ChecklistItem{
			{"no_sale_or_sharing", "Prohibits selling or sharing the personal information"},
			{"specified_purpose", "Identifies the specific business purpose of the processing"},
			{"purpose_limitation", "Prohibits retaining, using or disclosing it for any other purpose or outside the direct relationship"},
			{"no_combining", "Prohibits combining it with personal information from other sources, except as allowed"},
			{"same_protection", "Requires CCPA compliance and the same level of privacy protection"},
			{"reasonable_steps", "Lets you take reasonable steps to ensure its use is consistent with your obligations"},
			{"notify_if_unable", "Requires notice if it can no longer meet its obligations"},
			{"stop_and_remediate", "Lets you stop and remediate unauthorized use"},
			{"subcontractors", "Requires notice of subcontractors bound by the same terms"},
			{"consumer_requests", "Requires cooperation with consumer requests"},
		},
		ContractorChecklist: []ChecklistItem{
			{"certification", "Contractor certifies it understands and will comply with the restrictions"},
		},
		ThirdPartyChecklist: []ChecklistItem{
			{"limited_purposes", "Limits the use to the specified purposes of the sale or sharing"},
			{"same_protection", "Requires CCPA compliance and the same level of privacy protection"},
			{"reasonable_steps", "Lets you take reasonable steps to ensure its use is consistent with your obligations"},
			{"notify_if_unable", "Requires notice if it can no longer meet its obligations"},
			{"stop_and_remediate", "Lets you stop and remediate unauthorized use"},
		},
		ReviewMonths: map[Risk]int{Low: 36, Medium: 24, High: 12},
	}
}

// Package registers the ccpa_vendors migration and ccpa:vendors.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := DefaultConfig()
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(&VendorsCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// Checklist is the contract terms role requires: contractors add theirs to the service
// provider ones.
func (p *Package) Checklist(role Role) []ChecklistItem {
	switch role {
	case ThirdParty:
		return p.config.ThirdPartyChecklist
	case Contractor:
		return append(append([]ChecklistItem{}, p.config.ServiceProviderChecklist...), p.config.ContractorChecklist...)
	default:
		return p.config.ServiceProviderChecklist
	}
}

// MissingChecklistItems lists the keys of the terms the vendor's role requires not ticked yet.
func (p *Package) MissingChecklistItems(v Vendor) []string {
	missing := []string{}
	for _, item := range p.Checklist(v.Role) {
		if v.DpaChecklist == nil || !v.DpaChecklist.V[item.Key] {
			missing = append(missing, item.Key)
		}
	}
	return missing
}

// NextReviewAt is the last review (or the creation) plus the risk tier's interval.
func (p *Package) NextReviewAt(v Vendor) time.Time {
	months, ok := p.config.ReviewMonths[v.Risk]
	if !ok {
		months = 12
	}
	from := v.CreatedAt
	if v.ReviewedAt != nil {
		from = *v.ReviewedAt
	}
	return from.AddDate(0, months, 0)
}

// Issues lists the gaps to fix. Every role needs a contract. An ended relationship only owes
// the confirmation that the data was deleted or returned.
func (p *Package) Issues(ctx context.Context, v Vendor) []Issue {
	issues := []Issue{}
	if v.TerminatedAt != nil {
		if v.DataReturnedAt == nil {
			issues = append(issues, DataReturnPending)
		}
		return issues
	}
	switch {
	case v.DpaSignedAt == nil:
		issues = append(issues, AgreementMissing)
	case v.DpaExpiresAt != nil && v.DpaExpiresAt.Before(date.Today(ctx)):
		issues = append(issues, AgreementExpired)
	}
	if v.DpaSignedAt != nil && len(p.MissingChecklistItems(v)) > 0 {
		issues = append(issues, AgreementIncomplete)
	}
	if p.NextReviewAt(v).Before(date.Now(ctx)) {
		issues = append(issues, ReviewDue)
	}
	return issues
}

// Active returns the vendors not terminated, by name.
func Active(ctx context.Context) ([]Vendor, error) {
	return model.Query[Vendor]().WhereNull("terminated_at").OrderBy("name").Get(ctx)
}

// MarkReviewed records a review now.
func MarkReviewed(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"reviewed_at": date.Now(ctx)})
}

// Terminate records that the contract ended.
func Terminate(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"terminated_at": date.Now(ctx)})
}

// ConfirmDataReturned records that the vendor deleted or returned the data.
func ConfirmDataReturned(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"data_returned_at": date.Now(ctx)})
}

// Row is one row of the ccpa:vendors report.
type Row struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Role       Role    `json:"role"`
	Risk       Risk    `json:"risk"`
	NextReview string  `json:"next_review,omitempty"`
	Issues     []Issue `json:"issues"`
}

// Report lists every vendor (or only those with issues), by name.
func (p *Package) Report(ctx context.Context, onlyIssues bool) ([]Row, error) {
	vendors, err := model.Query[Vendor]().OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	rows := []Row{}
	for _, v := range vendors {
		row := Row{ID: v.ID, Name: v.Name, Role: v.Role, Risk: v.Risk, Issues: p.Issues(ctx, v)}
		if v.TerminatedAt == nil {
			row.NextReview = p.NextReviewAt(v).Format(time.DateOnly)
		}
		if !onlyIssues || len(row.Issues) > 0 {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// VendorsCommand is ccpa:vendors [--json] [--issues].
type VendorsCommand struct{ json, issues bool }

func (*VendorsCommand) Name() string { return "ccpa:vendors" }
func (*VendorsCommand) Description() string {
	return "List the service providers, contractors and third parties you disclose personal information to and what each one still owes"
}
func (c *VendorsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.json, "json", false, "Output as JSON")
	flags.BoolVar(&c.issues, "issues", false, "Only vendors with issues")
}
func (c *VendorsCommand) Run(ctx context.Context, out *console.Console) error {
	rows, err := From(ctx).Report(ctx, c.issues)
	if err != nil {
		return err
	}
	if c.json {
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		out.Line(string(b))
		return nil
	}
	if len(rows) == 0 {
		out.Info("No vendors to show.")
		return nil
	}
	withIssues := 0
	for _, row := range rows {
		next := row.NextReview
		if next == "" {
			next = "-"
		}
		out.Linef("#%d %s (%s, %s risk) next review: %s", row.ID, row.Name, row.Role, row.Risk, next)
		for _, issue := range row.Issues {
			out.Linef("    - %s", issue.Description())
		}
		if len(row.Issues) > 0 {
			withIssues++
		}
	}
	if withIssues > 0 {
		out.Linef("%d vendor(s) with issues.", withIssues)
	}
	return nil
}

// Migrations creates ccpa_vendors; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_200100_create_ccpa_vendors_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "ccpa_vendors", func(t *schema.Blueprint) {
		t.ID()
		t.String("name")
		t.String("role").Length(20)
		t.Text("services").Nullable()
		t.Text("business_purpose").Nullable()
		t.JSON("data_categories").Nullable()
		t.String("risk").Length(10).Default("medium")
		t.Date("dpa_signed_at").Nullable()
		t.Date("dpa_expires_at").Nullable()
		t.JSON("dpa_checklist").Nullable()
		t.String("contact").Nullable()
		t.Timestamp("reviewed_at").Nullable()
		t.Timestamp("terminated_at").Nullable()
		t.Timestamp("data_returned_at").Nullable()
		t.Text("notes").Nullable()
		t.Timestamps()
	})
}}}
