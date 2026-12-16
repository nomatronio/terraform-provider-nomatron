# Changelog

## Unreleased

### Fixed

- Resources deleted outside Terraform are now removed from state on refresh when the Nomatron API confirms they are gone. The group membership resource and data source require a Nomatron server that supports `include=users`.
