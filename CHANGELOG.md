# Changelog

## Unreleased

### Fixed

- Resources deleted outside Terraform are now removed from state on refresh when the Nomatron API confirms they are gone. The group membership resource and data source require a Nomatron server that supports `include=users`.
- Refreshing `nomatron_group_member`, `nomatron_organization_member`, or `nomatron_oidc_group_mapping` removes the resource from state when a complete list returns successfully and does not include it, and keeps state with an error when that list fails, redirects, or is incomplete.
