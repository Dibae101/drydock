// Package warehouse supplies the reviewed, disposable integration exercise.
package warehouse

import "embed"

// Include only the example and its declarative deployment inputs. Never embed
// operator inventories, Terraform state, local builds or evidence from a run.
//
//go:embed Dockerfile lab/warehouse.groovy lab/terraform/main.tf
//go:embed lab/site.yml lab/infra.yml lab/images.yml lab/cluster.yml lab/ci.yml
//go:embed lab/plan.yml lab/preview.yml lab/apply.yml lab/rehearse.yml lab/release.yml
//go:embed lab/endpoints.yml lab/health.yml lab/stock.yml lab/monitoring.yml lab/verify.yml
//go:embed lab/recover.yml lab/destroy.yml lab/restore.yml lab/checks.yml
//go:embed src/Warehouse.slnx src/Warehouse.Api/Program.cs src/Warehouse.Api/Warehouse.Api.csproj
//go:embed src/Warehouse.Core/Reservation.cs src/Warehouse.Core/Warehouse.Core.csproj
//go:embed src/Warehouse.Specs/Program.cs src/Warehouse.Specs/Warehouse.Specs.csproj
var Files embed.FS
