terraform {
  required_version = "~> 1.17"
  required_providers {
    docker = {
      source = "kreuzwerker/docker"
      version = "~> 3.9"
    }
  }
}
provider "docker" {
  host = "unix:///run/user/1001/docker.sock"
}
resource "docker_network" "app" {
  name = "drydock-komickart-net"
}
resource "docker_volume" "data" {
  name = "drydock-komickart-data"
  lifecycle {
    prevent_destroy = true
  }
}
resource "docker_volume" "media" {
  name = "drydock-komickart-media"
  lifecycle {
    prevent_destroy = true
  }
}
