terraform {
  required_version = ">= 1.11.0"
  required_providers {
    kubernetes = { source = "hashicorp/kubernetes", version = "2.38.0" }
    random     = { source = "hashicorp/random", version = "3.7.2" }
  }
}

provider "kubernetes" {
  config_path    = abspath("${path.module}/../kube.config")
  config_context = "kind-${var.run_id}"
}

variable "run_id" {
  type = string
  validation {
    condition     = can(regex("^ddw-[a-z0-9]{8}$", var.run_id))
    error_message = "Only a disposable warehouse cluster is allowed."
  }
}
variable "stage" {
  type = string
  validation {
    condition     = contains(["rehearsal", "live", "fault"], var.stage)
    error_message = "Invalid warehouse phase."
  }
}

resource "kubernetes_namespace_v1" "lab" {
  metadata {
    name = var.run_id
  }
}
resource "random_password" "credential" {
  for_each = toset(["postgres", "grafana"])
  length   = 36
  special  = false
}
resource "kubernetes_secret_v1" "credentials" {
  metadata {
    name      = "credentials"
    namespace = kubernetes_namespace_v1.lab.metadata[0].name
  }
  data = { for k, v in random_password.credential : k => v.result }
}

locals {
  ports = { postgres = 5432, warehouse = 8127, prometheus = 9090, grafana = 3000 }
  images = {
    postgres   = "postgres:17-alpine"
    warehouse  = "warehouse:${var.run_id}"
    prometheus = "prom/prometheus:v3.5.0"
    grafana    = "grafana/grafana:12.2.0"
  }
  checks = { warehouse = "/ready", prometheus = "/-/ready", grafana = "/api/health" }
  env = {
    postgres = { POSTGRES_DB = "warehouse", POSTGRES_USER = "warehouse" }
    warehouse = {
      RELEASE_ID       = var.stage
      REJECT_CANDIDATE = tostring(var.stage == "fault")
    }
    grafana = {
      GF_ANALYTICS_REPORTING_ENABLED = "false"
      GF_ANALYTICS_CHECK_FOR_UPDATES = "false"
      GF_AUTH_ANONYMOUS_ENABLED      = "true"
      GF_AUTH_ANONYMOUS_ORG_ROLE     = "Viewer"
      GF_USERS_ALLOW_SIGN_UP         = "false"
      GF_PLUGINS_PREINSTALL_DISABLED = "true"
    }
    prometheus = {}
  }
  auth = {
    postgres   = { POSTGRES_PASSWORD = "postgres" }
    warehouse  = { PGPASSWORD = "postgres" }
    grafana    = { GF_SECURITY_ADMIN_PASSWORD = "grafana" }
    prometheus = {}
  }
  mounts = {
    prometheus = { prometheus = "/etc/prometheus" }
    grafana = {
      datasource = "/etc/grafana/provisioning/datasources"
      dashboard  = "/etc/grafana/provisioning/dashboards"
      panels     = "/etc/warehouse"
    }
    postgres  = {}
    warehouse = {}
  }
  config = {
    prometheus = {
      "prometheus.yml" = yamlencode({
        global = { scrape_interval = "3s", scrape_timeout = "2s" }
        scrape_configs = [{
          job_name       = "warehouse"
          static_configs = [{ targets = ["warehouse:8127"] }]
        }]
      })
    }
    datasource = {
      "warehouse.yaml" = yamlencode({
        apiVersion = 1
        datasources = [{
          name = "Warehouse", uid = "warehouse-prom", type = "prometheus"
          access = "proxy", url = "http://prometheus:9090", isDefault = true
        }]
      })
    }
    dashboard = {
      "provider.yaml" = yamlencode({
        apiVersion = 1
        providers = [{ name = "Warehouse", type = "file", options = { path = "/etc/warehouse" } }]
      })
    }
    panels = {
      "warehouse.json" = jsonencode({
        title = "Warehouse operations", uid = "warehouse", schemaVersion = 39
        panels = [for i, m in ["warehouse_reservations", "warehouse_dispatched"] : {
          id = i + 1, type = "stat", title = i == 0 ? "Reservations" : "Dispatched"
          datasource = { type = "prometheus", uid = "warehouse-prom" }
          gridPos = { x = 12 * i, y = 0, w = 12, h = 8 }
          targets = [{ refId = "A", expr = m, instant = true }]
        }]
      })
    }
  }
}

resource "kubernetes_config_map_v1" "config" {
  for_each = local.config
  metadata {
    name      = each.key
    namespace = kubernetes_namespace_v1.lab.metadata[0].name
  }
  data = each.value
}

resource "kubernetes_service_v1" "service" {
  for_each = local.ports
  metadata {
    name      = each.key
    namespace = kubernetes_namespace_v1.lab.metadata[0].name
  }
  spec {
    type     = "ClusterIP"
    selector = { app = each.key }
    port {
      port        = each.value
      target_port = each.value
    }
  }
}

resource "kubernetes_deployment_v1" "app" {
  for_each         = local.ports
  wait_for_rollout = false # Ansible checks readiness, including the deliberately failed canary.
  metadata {
    name      = each.key
    namespace = kubernetes_namespace_v1.lab.metadata[0].name
  }
  spec {
    replicas = 1
    selector {
      match_labels = { app = each.key }
    }
    strategy {
      type = each.key == "postgres" ? "Recreate" : "RollingUpdate"
      dynamic "rolling_update" {
        for_each = each.key == "postgres" ? [] : [1]
        content {
          max_unavailable = "0"
          max_surge       = "1"
        }
      }
    }
    template {
      metadata {
        labels = { app = each.key, stage = each.key == "warehouse" ? var.stage : "shared" }
      }
      spec {
        automount_service_account_token  = false
        termination_grace_period_seconds = 10
        dynamic "init_container" {
          for_each = each.key == "warehouse" ? [1] : []
          content {
            name              = "wait-for-db"
            image             = local.images.postgres
            image_pull_policy = "Never"
            command           = ["pg_isready", "-h", "postgres", "-U", "warehouse", "-t", "5"]
          }
        }
        container {
          name              = each.key
          image             = local.images[each.key]
          image_pull_policy = "Never"
          port {
            container_port = each.value
          }
          dynamic "env" {
            for_each = local.env[each.key]
            content {
              name  = env.key
              value = env.value
            }
          }
          dynamic "env" {
            for_each = local.auth[each.key]
            content {
              name = env.key
              value_from {
                secret_key_ref {
                  name = kubernetes_secret_v1.credentials.metadata[0].name
                  key  = env.value
                }
              }
            }
          }
          readiness_probe {
            period_seconds    = 3
            timeout_seconds   = 2
            failure_threshold = 2
            dynamic "http_get" {
              for_each = each.key == "postgres" ? [] : [local.checks[each.key]]
              content {
                path = http_get.value
                port = each.value
              }
            }
            dynamic "exec" {
              for_each = each.key == "postgres" ? [1] : []
              content {
                command = ["pg_isready", "-U", "warehouse"]
              }
            }
          }
          resources {
            requests = { memory = "96Mi", cpu = "40m" }
            limits   = { memory = "640Mi", cpu = "1" }
          }
          dynamic "volume_mount" {
            for_each = local.mounts[each.key]
            content {
              name       = volume_mount.key
              mount_path = volume_mount.value
              read_only  = true
            }
          }
          dynamic "volume_mount" {
            for_each = each.key == "postgres" ? [1] : []
            content {
              name       = "data"
              mount_path = "/var/lib/postgresql/data"
            }
          }
        }
        dynamic "volume" {
          for_each = local.mounts[each.key]
          content {
            name = volume.key
            config_map {
              name = kubernetes_config_map_v1.config[volume.key].metadata[0].name
            }
          }
        }
        dynamic "volume" {
          for_each = each.key == "postgres" ? [1] : []
          content {
            name = "data"
            empty_dir {}
          }
        }
      }
    }
  }
  depends_on = [kubernetes_service_v1.service]
}

output "urls" {
  value = { for k, v in kubernetes_service_v1.service : k => "http://${v.spec[0].cluster_ip}:${local.ports[k]}" if k != "postgres" }
}
