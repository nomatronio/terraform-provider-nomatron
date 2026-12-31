# Changelog

## Unreleased

### Breaking changes

- Replace `vcs_github_id` with the required `vcs_connection_id` on `nomatron_application`. Update data source references too. Existing GitHub integrations keep the same UUID. Terraform drops the old field during state upgrade and reads the connection from Nomatron on refresh.

### Features

- Manage GitLab and generic Git connections with `nomatron_vcs_connection`. Look up GitHub, GitLab and Git connections by UUID with the matching data source. Increment `credentials_version` to rotate write-only credentials.
- Manage and read deployment freezes with `nomatron_environment_freeze_window`. Active freeze reductions require an override reason and permission.
- Change an application's connection and repository URL in place.
- Configure pull request comment plans and fork permissions on applications and environments. The corresponding data sources report the configured settings and the effective policy returned by Nomatron. These settings require a Nomatron server with comment-triggered plan support. Omitted comment-plan and fork-plan attributes default to off. An upgrade or a configuration that does not set them sends false or an empty allowlist, which turns off settings enabled outside Terraform unless those attributes are set explicitly.

### Bug fixes

- Approval policy updates preserve comment requirements, patterns and hints on default and environment rules. Both the resource and data source expose the settings.
- Destroy actions send the current apply request body without requesting a freeze override.
- Provider tokens and TLS private keys are marked sensitive. The provider rejects redirects on writes to avoid replaying credentials.
- Resources deleted outside Terraform are now removed from state on refresh when the Nomatron API confirms they are gone. The group membership resource and data source require a Nomatron server that supports `include=users`.
- Refreshing `nomatron_group_member`, `nomatron_organization_member`, or `nomatron_oidc_group_mapping` removes the resource from state when a complete list returns successfully and does not include it, and keeps state with an error when that list fails, redirects, or is incomplete.
