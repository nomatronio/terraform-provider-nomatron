# Changelog

## Unreleased

### Added

- Configure pull request comment plans and fork permissions on applications and environments. The corresponding data sources report the configured settings and the effective policy returned by Nomatron. These settings require a Nomatron server with comment-triggered plan support. Omitted comment-plan and fork-plan attributes default to off. An upgrade or a configuration that does not set them sends false or an empty allowlist, which turns off settings enabled outside Terraform unless those attributes are set explicitly.

### Fixed

- Resources deleted outside Terraform are now removed from state on refresh when the Nomatron API confirms they are gone. The group membership resource and data source require a Nomatron server that supports `include=users`.
- Refreshing `nomatron_group_member`, `nomatron_organization_member`, or `nomatron_oidc_group_mapping` removes the resource from state when a complete list returns successfully and does not include it, and keeps state with an error when that list fails, redirects, or is incomplete.
