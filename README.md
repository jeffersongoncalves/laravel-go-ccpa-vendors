![Laravel Go CCPA Vendors](banners/laravel-go-ccpa-vendors.png)

# Laravel Go CCPA Vendors

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-ccpa-vendors?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-ccpa-vendors/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-ccpa-vendors/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-ccpa-vendors/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-ccpa-vendors?style=flat-square)](LICENSE.md)

CCPA/CPRA vendor register for [Laravel for Go](https://go.laravel.com): the service providers, contractors and third parties you disclose personal information to, the contract terms each role requires (Cal. Civ. Code §1798.100(d); CCPA Regulations §§7050, 7051 and 7053), periodic reviews and offboarding. `Issues` tells what each vendor still owes.

Go port of [jeffersongoncalves/laravel-ccpa-vendors](https://github.com/jeffersongoncalves/laravel-ccpa-vendors).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-ccpa-vendors
```

```go
import "github.com/jeffersongoncalves/laravel-go-ccpa-vendors"

laravel.Options{
	Packages: []laravel.Package{ccpavendors.New()}, // ccpa_vendors migration + ccpa:vendors
}
```

`ccpavendors.New(func(cfg *ccpavendors.Config){ ... })` changes the contract terms or the review intervals (`ReviewMonths`: low 36, medium 24, high 12):

| Role | Terms |
|---|---|
| `ServiceProvider` | `ServiceProviderChecklist` (10): no sale or sharing, specified purpose, purpose limitation, no combining, same protection, reasonable steps, notify if unable, stop and remediate, subcontractors, consumer requests |
| `Contractor` | the service provider terms + `ContractorChecklist` (certification) |
| `ThirdParty` | `ThirdPartyChecklist` (5): limited purposes, same protection, reasonable steps, notify if unable, stop and remediate |

## Usage

```go
signed := must(date.Parse("2026-01-10"))
checklist := db.NewJSON(map[string]bool{"no_sale_or_sharing": true})
shipping := ccpavendors.Vendor{Name: "ShipFast", Role: ccpavendors.ServiceProvider,
	Risk: ccpavendors.High, DpaSignedAt: &signed, DpaChecklist: &checklist}
model.Create(ctx, &shipping)

vendors := ccpavendors.From(ctx)
vendors.Issues(ctx, shipping)                // [agreement_incomplete]
vendors.MissingChecklistItems(shipping)      // keys not ticked
vendors.Checklist(ccpavendors.Contractor)    // the terms a role requires
vendors.NextReviewAt(shipping)

ccpavendors.MarkReviewed(ctx, &shipping)
ccpavendors.Terminate(ctx, &shipping)        // then it only owes the data return
ccpavendors.ConfirmDataReturned(ctx, &shipping)
ccpavendors.Active(ctx)
vendors.Report(ctx, true)                    // only vendors with issues
```

```bash
your-app ccpa:vendors [--issues] [--json]
```

Errors come back as `error` (query errors). Differences from the PHP package: the checks are methods of the registered package (they need its config), and review intervals are months instead of interval strings.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
