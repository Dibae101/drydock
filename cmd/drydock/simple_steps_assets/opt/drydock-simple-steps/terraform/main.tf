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
  name = "drydock-simple-steps-net"
  internal = true
}
resource "docker_volume" "workspace" {
  name = "drydock-simple-steps-data"
  lifecycle {
    prevent_destroy = true
  }
}
resource "docker_network" "edge" {
  name = "drydock-simple-steps-edge"
}
