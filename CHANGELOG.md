# Changelog

## [0.9.0](https://github.com/blairham/stack-spec/compare/v0.8.0...v0.9.0) (2026-12-28)


### ⚠ BREAKING CHANGES

* **stack:** Service.Command and Service.Entrypoint are *stack.Command instead of []string (use stack.ArgsCommand or stack.ShellCommand, and Argv). Stack files are unchanged: a list still reads as before.

### Added

* **stack:** files, init steps, sidecars, fsGroup and shell-string commands in the model ([#46](https://github.com/blairham/stack-spec/issues/46)) ([7c00ba8](https://github.com/blairham/stack-spec/commit/7c00ba8135b2401e24f20a579f7cf4309cab9e5a)), closes [#45](https://github.com/blairham/stack-spec/issues/45)

## [0.8.0](https://github.com/blairham/stack-spec/compare/v0.7.0...v0.8.0) (2026-12-28)


### Added

* **engine:** a driver says its session kinds before an engine is opened ([#43](https://github.com/blairham/stack-spec/issues/43)) ([bcbb385](https://github.com/blairham/stack-spec/commit/bcbb385254316815540a24c99ea964121571b189))

## [0.7.0](https://github.com/blairham/stack-spec/compare/v0.6.0...v0.7.0) (2026-12-28)


### Added

* **plugin:** engine plugin protocol ([#40](https://github.com/blairham/stack-spec/issues/40)) ([4ca3b0c](https://github.com/blairham/stack-spec/commit/4ca3b0c6828139a2c984331491879bf518c93a44))

## [0.6.0](https://github.com/blairham/stack-spec/compare/v0.5.0...v0.6.0) (2026-12-28)


### Added

* **stack:** encode a stack back to stack.yaml ([#38](https://github.com/blairham/stack-spec/issues/38)) ([0001da5](https://github.com/blairham/stack-spec/commit/0001da5fea7b43bd44d74de8255f22d21103fcd7)), closes [#36](https://github.com/blairham/stack-spec/issues/36)

## [0.5.0](https://github.com/blairham/stack-spec/compare/v0.4.0...v0.5.0) (2026-12-28)


### Added

* **conformance:** check that an engine refuses a session of a kind it does not accept ([#27](https://github.com/blairham/stack-spec/issues/27)) ([7bd1c5b](https://github.com/blairham/stack-spec/commit/7bd1c5bea6ae7713c1342060afea46230c6ddb70))

## [0.4.0](https://github.com/blairham/stack-spec/compare/v0.3.0...v0.4.0) (2026-12-28)


### Added

* **backends:** addons: lists in backends and defaults ([#21](https://github.com/blairham/stack-spec/issues/21)) ([228966e](https://github.com/blairham/stack-spec/commit/228966e5d5e02ad18c48bf0d092f87330bef7911))
* **backends:** plugins: version constraints ([#22](https://github.com/blairham/stack-spec/issues/22)) ([33b4f19](https://github.com/blairham/stack-spec/commit/33b4f196bc2018b364bb4ee6a684aca09f5dae62))
* session kinds and engines with no Kubernetes cluster ([#25](https://github.com/blairham/stack-spec/issues/25)) ([b40ef01](https://github.com/blairham/stack-spec/commit/b40ef0126ba4ce35df391bd0b8e34c2835c39dc6))

## [0.3.0](https://github.com/blairham/stack-spec/compare/v0.2.0...v0.3.0) (2026-12-27)


### Added

* **backends:** --set and environment overrides of a resolved backend ([#15](https://github.com/blairham/stack-spec/issues/15)) ([2f16e74](https://github.com/blairham/stack-spec/commit/2f16e7467f01a8e47cf0fb9d16b82716abc9e3cb)), closes [#14](https://github.com/blairham/stack-spec/issues/14)

## [0.2.0](https://github.com/blairham/stack-spec/compare/v0.1.0...v0.2.0) (2026-12-24)


### Added

* **backends:** let vcluster: carry the vcluster layer's options ([#10](https://github.com/blairham/stack-spec/issues/10)) ([d36054c](https://github.com/blairham/stack-spec/commit/d36054cd327e18fcec4bd56f6705441f84873c37))

## [0.1.0](https://github.com/blairham/stack-spec/compare/v0.0.0...v0.1.0) (2026-12-24)


### Added

* **stack:** a mode for a secret mounted as a file ([#8](https://github.com/blairham/stack-spec/issues/8)) ([cb039e6](https://github.com/blairham/stack-spec/commit/cb039e6057ed4cc1dfdb4cd0bc0abf6b675befc0))
* **stack:** anonymous volumes and a size for tmpfs volumes ([#7](https://github.com/blairham/stack-spec/issues/7)) ([d0536a8](https://github.com/blairham/stack-spec/commit/d0536a8905b3ba051a9572d8d2fe5cc7e6ae0393))

## 0.0.0 (2026-12-23)


### Added

* **backends:** backends.yaml, flags and precedence ([#4](https://github.com/blairham/stack-spec/issues/4)) ([4d3c8d0](https://github.com/blairham/stack-spec/commit/4d3c8d09f6dcdb1c67c394ad58615ab21df2d8bc))
* **conformance:** engine and backends-entry suites ([#5](https://github.com/blairham/stack-spec/issues/5)) ([cd76d4e](https://github.com/blairham/stack-spec/commit/cd76d4eb442b9df7f979bf242d68748efe0fd729))
* **engine:** registry, capability checks and typed errors ([#3](https://github.com/blairham/stack-spec/issues/3)) ([116716b](https://github.com/blairham/stack-spec/commit/116716b3cf6fc72690bb0f5a72dad8f823f6d5b9))
* propose the public API as stubs ([#1](https://github.com/blairham/stack-spec/issues/1)) ([510ce99](https://github.com/blairham/stack-spec/commit/510ce99db3d5e14146bf9313fd82bc6413d71cd0))
* **stack:** decode, merge and validate stack files ([#2](https://github.com/blairham/stack-spec/issues/2)) ([f044b27](https://github.com/blairham/stack-spec/commit/f044b2751073e409cdfabf537f73d054e750b646))

## Changelog

All notable changes to stack-spec are recorded here. A release's notes are its section here.
release-please writes every section, the first (0.0.0) included, from the Conventional Commit
titles of the pull requests it carries (see CONTRIBUTING.md); edit a title, not this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Pre-stable releases (`v0.x.y`)
make no API-stability promise.
