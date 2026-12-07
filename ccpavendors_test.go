package ccpavendors_test

import (
	"slices"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/jeffersongoncalves/laravel-go-ccpa-vendors"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestContractorsAddTheCertificationToTheServiceProviderTerms(t *testing.T) {
	cfg := ccpavendors.DefaultConfig()
	if len(cfg.ServiceProviderChecklist) != 10 || cfg.ContractorChecklist[0].Key != "certification" || len(cfg.ThirdPartyChecklist) != 5 {
		t.Errorf("defaults = %+v", cfg)
	}
	if n := len(ccpavendors.New().Checklist(ccpavendors.Contractor)); n != 11 {
		t.Errorf("contractor terms = %d", n)
	}
}

func TestIssuesFollowTheVendorLifecycle(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{ccpavendors.New(func(cfg *ccpavendors.Config) {
			cfg.ServiceProviderChecklist = []ccpavendors.ChecklistItem{{"no_sale_or_sharing", "No sale"}, {"specified_purpose", "Purpose"}}
		})},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
	ctx := client.Context()
	vendors := ccpavendors.From(ctx)
	issues := func(v ccpavendors.Vendor, want ...ccpavendors.Issue) {
		t.Helper()
		if got := vendors.Issues(ctx, v); !slices.Equal(got, want) {
			t.Errorf("%s issues = %v, want %v", v.Name, got, want)
		}
	}
	ticked := func(keys ...string) *db.JSON[map[string]bool] {
		m := map[string]bool{}
		for _, k := range keys {
			m[k] = true
		}
		j := db.NewJSON(m)
		return &j
	}

	signed := must(date.Parse("2026-01-10"))
	purpose := "Deliver orders"
	shipping := ccpavendors.Vendor{Name: "ShipFast", Role: ccpavendors.ServiceProvider, Risk: ccpavendors.High,
		BusinessPurpose: &purpose, DpaSignedAt: &signed, DpaChecklist: ticked("no_sale_or_sharing")}
	ok(t, model.Create(ctx, &shipping))
	if got := vendors.MissingChecklistItems(shipping); !slices.Equal(got, []string{"specified_purpose"}) {
		t.Errorf("missing = %v", got)
	}
	issues(shipping, ccpavendors.AgreementIncomplete)

	contractor := ccpavendors.Vendor{Name: "DevShop", Role: ccpavendors.Contractor, DpaSignedAt: &signed,
		DpaChecklist: ticked("no_sale_or_sharing", "specified_purpose")}
	ok(t, model.Create(ctx, &contractor))
	if got := vendors.MissingChecklistItems(contractor); !slices.Equal(got, []string{"certification"}) {
		t.Errorf("contractors also certify: missing = %v", got)
	}

	ads := ccpavendors.Vendor{Name: "AdNet", Role: ccpavendors.ThirdParty, CreatedAt: time.Now().AddDate(-4, 0, 0)}
	ok(t, model.Create(ctx, &ads))
	if ads.Risk != ccpavendors.Medium {
		t.Errorf("default risk = %s", ads.Risk)
	}
	issues(ads, ccpavendors.AgreementMissing, ccpavendors.ReviewDue) // third parties need a contract too
	if n := len(must(vendors.Report(ctx, true))); n != 3 {
		t.Errorf("report with issues = %d", n)
	}
	client.Command("ccpa:vendors --issues").AssertSuccessful().
		AssertOutputContains("The contract misses required terms").AssertOutputContains("3 vendor(s) with issues.")

	ok(t, ccpavendors.Terminate(ctx, &shipping))
	issues(shipping, ccpavendors.DataReturnPending)
	ok(t, ccpavendors.ConfirmDataReturned(ctx, &shipping))
	issues(shipping)
	var names []string
	for _, v := range must(ccpavendors.Active(ctx)) {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"AdNet", "DevShop"}) {
		t.Errorf("active = %v", names)
	}

	ok(t, ccpavendors.MarkReviewed(ctx, &ads))
	if !vendors.NextReviewAt(ads).After(time.Now().AddDate(0, 23, 0)) {
		t.Errorf("next review = %v", vendors.NextReviewAt(ads))
	}
	rows := must(vendors.Report(ctx, false))
	if len(rows) != 3 || rows[2].NextReview != "" {
		t.Errorf("rows = %+v: terminated vendors are not reviewed", rows)
	}
}
