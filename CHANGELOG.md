# Changelog

## [0.10.1](https://github.com/davisbuilds/engram/compare/v0.10.0...v0.10.1) (2026-12-30)


### Bug Fixes

* default Claude curation to the newest Sonnet ([#115](https://github.com/davisbuilds/engram/issues/115)) ([ca5c32b](https://github.com/davisbuilds/engram/commit/ca5c32bc6dc477189e5ed273bc9262bee3587564))

## [0.10.0](https://github.com/davisbuilds/engram/compare/v0.9.0...v0.10.0) (2026-12-16)


### Features

* claim legacy imports on the writer and stamp curated ones ([#109](https://github.com/davisbuilds/engram/issues/109)) ([2c0d5d4](https://github.com/davisbuilds/engram/commit/2c0d5d40937a08be0ef7a55c5180c0229c83c47d))

## [0.9.0](https://github.com/davisbuilds/engram/compare/v0.8.5...v0.9.0) (2026-12-15)


### ⚠ BREAKING CHANGES

* stop sync rendering a memory onto its own source ([#108](https://github.com/davisbuilds/engram/issues/108))

### Features

* stop sync rendering a memory onto its own source ([#108](https://github.com/davisbuilds/engram/issues/108)) ([4627d66](https://github.com/davisbuilds/engram/commit/4627d6688a84dd6d08d410cd230c4b64aec2d44e))


### Bug Fixes

* surface Codex v2 memory coverage ([#103](https://github.com/davisbuilds/engram/issues/103)) ([0cea149](https://github.com/davisbuilds/engram/commit/0cea1492d6d9ed9d0f88b33d9e5baa257d82bb6c))
* update or remove every duplicate Codex note ([#107](https://github.com/davisbuilds/engram/issues/107)) ([71ecf50](https://github.com/davisbuilds/engram/commit/71ecf504d8d0a2c4e8a9fca03478b11cbea6f1a7))
* write through symlinks and keep file modes on atomic writes ([#106](https://github.com/davisbuilds/engram/issues/106)) ([362d562](https://github.com/davisbuilds/engram/commit/362d562cd96804138ea78beaf870c2a7f166289e))

## [0.8.5](https://github.com/davisbuilds/engram/compare/v0.8.4...v0.8.5) (2026-12-11)


### Bug Fixes

* **build:** require Go 1.27.5 for the JSON security fix ([#102](https://github.com/davisbuilds/engram/issues/102)) ([05126de](https://github.com/davisbuilds/engram/commit/05126de243051ee94daf8483eeba54186086e354))
* resolve configured separate Git worktrees ([#101](https://github.com/davisbuilds/engram/issues/101)) ([cc8342b](https://github.com/davisbuilds/engram/commit/cc8342b37a8d8fa83b8f4c6e47d2a272d9f1dfc0))
* surface terminal Codex curation failures ([#99](https://github.com/davisbuilds/engram/issues/99)) ([705ebfe](https://github.com/davisbuilds/engram/commit/705ebfe2f375a64a112bbea4a64a4ce56ead6a90))

## [0.8.4](https://github.com/davisbuilds/engram/compare/v0.8.3...v0.8.4) (2026-12-10)


### Bug Fixes

* resolve Codex project scope across worktrees ([#96](https://github.com/davisbuilds/engram/issues/96)) ([96c537c](https://github.com/davisbuilds/engram/commit/96c537c6577018f7c09e3a7c196f30a7e746affd))

## [0.8.3](https://github.com/davisbuilds/engram/compare/v0.8.2...v0.8.3) (2026-12-03)


### Bug Fixes

* preserve provenance on automatic import scope revisions ([#91](https://github.com/davisbuilds/engram/issues/91)) ([86f3d78](https://github.com/davisbuilds/engram/commit/86f3d78d43c2d1509d4c17618d76043a01165146))

## [0.8.2](https://github.com/davisbuilds/engram/compare/v0.8.1...v0.8.2) (2026-11-26)


### Bug Fixes

* guard curate and report reconcile apply outcomes ([#85](https://github.com/davisbuilds/engram/issues/85)) ([e92c963](https://github.com/davisbuilds/engram/commit/e92c9633aed44377f53fa6c7a7f6adce4eae2431))
* preserve native content in mixed Codex Task Groups ([#88](https://github.com/davisbuilds/engram/issues/88)) ([5a51484](https://github.com/davisbuilds/engram/commit/5a51484fd33499243c482bf831a2d07a3b78fdb8))
* warn when reusing a forgotten memory name ([#87](https://github.com/davisbuilds/engram/issues/87)) ([94fcb89](https://github.com/davisbuilds/engram/commit/94fcb8968bf4b58a30bbec649fad7def1ee9788c))

## [0.8.1](https://github.com/davisbuilds/engram/compare/v0.8.0...v0.8.1) (2026-11-23)


### Bug Fixes

* roll back failed batch memory restores ([#77](https://github.com/davisbuilds/engram/issues/77)) ([a3c4041](https://github.com/davisbuilds/engram/commit/a3c4041c78c40eeb14e9477c1a9acc8a14a05672))

## [0.8.0](https://github.com/davisbuilds/engram/compare/v0.7.0...v0.8.0) (2026-11-11)


### ⚠ BREAKING CHANGES

* **import:** `schema_version` is now `3`. `import --apply` exits `3` (not `0`) when a candidate is `invalid`, as `reconcile` already did. Shared-edit import rows report `canonical: "removed" | "unknown"` and `error` instead of prose in `differs`. A canonical lock that cannot be taken at all is `error.code = "lock"`, not the retryable `locked`.

### Bug Fixes

* **import:** judge every import candidate by one outcome state machine ([#69](https://github.com/davisbuilds/engram/issues/69)) ([f4d210a](https://github.com/davisbuilds/engram/commit/f4d210aac138027a39294656afa407487b82722e))

## [0.7.0](https://github.com/davisbuilds/engram/compare/v0.6.1...v0.7.0) (2026-11-07)


### Features

* **sync:** deliver selected memories to one harness ([#67](https://github.com/davisbuilds/engram/issues/67)) ([37649e6](https://github.com/davisbuilds/engram/commit/37649e69754952fad5c93634b82780eacaa2f69b))

## [0.6.1](https://github.com/davisbuilds/engram/compare/v0.6.0...v0.6.1) (2026-11-05)


### Bug Fixes

* **review:** use validated curation previews for memory review ([#66](https://github.com/davisbuilds/engram/issues/66)) ([2221970](https://github.com/davisbuilds/engram/commit/222197045b6601ff032202f2af86a9013d404141))
* update default curation models ([#63](https://github.com/davisbuilds/engram/issues/63)) ([ba304da](https://github.com/davisbuilds/engram/commit/ba304da4ccdc09dd63fc85c3fa2890d0dd52c34a))

## [0.6.0](https://github.com/davisbuilds/engram/compare/v0.5.0...v0.6.0) (2026-10-30)


### Features

* compare named native and canonical memories ([#59](https://github.com/davisbuilds/engram/issues/59)) ([3aec585](https://github.com/davisbuilds/engram/commit/3aec5859fa08e6996e333eb4d3e7e96ace994ebb))
* discover CLI capabilities and accept supplied proposals ([#61](https://github.com/davisbuilds/engram/issues/61)) ([7805e7e](https://github.com/davisbuilds/engram/commit/7805e7ed2598f9232dea719575716b1e7f6c8911))
* expose memory inventory and safer orphan leads ([#57](https://github.com/davisbuilds/engram/issues/57)) ([58429e4](https://github.com/davisbuilds/engram/commit/58429e4f0a7981ad9b2245359c9a27076873dadf))
* report stored memory volume and freshness evidence ([#62](https://github.com/davisbuilds/engram/issues/62)) ([0e99c35](https://github.com/davisbuilds/engram/commit/0e99c357c1ec8d6ff0b90f70885b19e6be792389))
* separate memory delivery from consumption evidence ([#60](https://github.com/davisbuilds/engram/issues/60)) ([a79f4db](https://github.com/davisbuilds/engram/commit/a79f4dba8672a5bd21ec663d8b53e92c692175b7))

## [0.5.0](https://github.com/davisbuilds/engram/compare/v0.4.1...v0.5.0) (2026-10-26)


### Features

* apply reviewed curation plans and serialize render snapshots ([#48](https://github.com/davisbuilds/engram/issues/48)) ([cce9a93](https://github.com/davisbuilds/engram/commit/cce9a934a3dc856579aab7355eef0c48a0a5ad2a))


### Bug Fixes

* **build:** require the Go 1.27.3 CA security patch ([#54](https://github.com/davisbuilds/engram/issues/54)) ([0ef5d23](https://github.com/davisbuilds/engram/commit/0ef5d236cb8adff447c40930e4945b606488a15b))
* report within-batch import name collisions ([#50](https://github.com/davisbuilds/engram/issues/50)) ([8d0a686](https://github.com/davisbuilds/engram/commit/8d0a6869298c5e3d974cbd75e57c6ed8cbe5bff5))

## [0.4.1](https://github.com/davisbuilds/engram/compare/v0.4.0...v0.4.1) (2026-10-08)


### Bug Fixes

* **curate:** pass the prompt on stdin and roll back a failed batch ([#42](https://github.com/davisbuilds/engram/issues/42)) ([6a8fa34](https://github.com/davisbuilds/engram/commit/6a8fa3435aaf0774ccdeba5d74980e602c9d4cbe))

## [0.4.0](https://github.com/davisbuilds/engram/compare/v0.3.0...v0.4.0) (2026-10-03)


### Features

* **config:** shared_index turns Claude's shared memory index off ([#40](https://github.com/davisbuilds/engram/issues/40)) ([4ffb831](https://github.com/davisbuilds/engram/commit/4ffb831a08cc5592b4b2b08f503e8a544823ff6c))

## [0.3.0](https://github.com/davisbuilds/engram/compare/v0.2.0...v0.3.0) (2026-10-02)


### ⚠ BREAKING CHANGES

* **cli:** reject malformed arguments, disable unlisted harnesses, envelope schema 2, curate timeout ([#26](https://github.com/davisbuilds/engram/issues/26))

### Features

* **cli:** migrate --shared retires the originals of shared memories ([#38](https://github.com/davisbuilds/engram/issues/38)) ([4c8bae8](https://github.com/davisbuilds/engram/commit/4c8bae8aa3473f9d11ed8192db60f24b7a98babf))
* **cli:** retire memories with forget, tombstones, orphan reports and detach ([#27](https://github.com/davisbuilds/engram/issues/27)) ([b3841b1](https://github.com/davisbuilds/engram/commit/b3841b1d52b02142ddcd1b763358513aed840989))
* **cli:** share narrows by cwd with --applies-cwd and --any-cwd ([#31](https://github.com/davisbuilds/engram/issues/31)) ([e0b7877](https://github.com/davisbuilds/engram/commit/e0b7877a6f2e46e2196802e6269e572d58249ab0))
* **import:** merge base: fast-forward native edits, canonical_ahead, and --keep ([#28](https://github.com/davisbuilds/engram/issues/28)) ([70cde38](https://github.com/davisbuilds/engram/commit/70cde38f19713d8d6191330c982d763779cc1a93))
* **sync:** import edits made in place to Claude's shared renders ([#37](https://github.com/davisbuilds/engram/issues/37)) ([589973c](https://github.com/davisbuilds/engram/commit/589973c3fb28ce00478d58d986b4293b33e4b941))
* **sync:** render Claude's shared memories once and import their index in every project ([#33](https://github.com/davisbuilds/engram/issues/33)) ([6e9769d](https://github.com/davisbuilds/engram/commit/6e9769d0ba26bf70b95bf028d54771afdad5249a))


### Bug Fixes

* **cli:** follow the main repository for Claude slugs and project scopes ([#34](https://github.com/davisbuilds/engram/issues/34)) ([f3b4a45](https://github.com/davisbuilds/engram/commit/f3b4a455677973e12ff714a8395bbed26e3bb924))
* **cli:** keep a settled scope quietly when a provisional import changes nothing ([#35](https://github.com/davisbuilds/engram/issues/35)) ([cf498a9](https://github.com/davisbuilds/engram/commit/cf498a9515a015a3405f332e67d84d3746052d9e))
* **cli:** reject malformed arguments, disable unlisted harnesses, envelope schema 2, curate timeout ([#26](https://github.com/davisbuilds/engram/issues/26)) ([e52a3b6](https://github.com/davisbuilds/engram/commit/e52a3b6859c8d44747cacea21e38ce1bdfc38252))
* **cli:** show claude-code lists the shared renders too ([#36](https://github.com/davisbuilds/engram/issues/36)) ([e8d789f](https://github.com/davisbuilds/engram/commit/e8d789fa07f463f71c784c9efefaa3e5fd0ac861))
* **import:** strip Codex consolidator echoes of engram notes ([#39](https://github.com/davisbuilds/engram/issues/39)) ([970766f](https://github.com/davisbuilds/engram/commit/970766fd4cb354d972fc61768ef7fa4625c7ca0a))
* **sync:** keep a re-tiered memory's Codex note out of other projects' stale sweep ([#32](https://github.com/davisbuilds/engram/issues/32)) ([888f9cc](https://github.com/davisbuilds/engram/commit/888f9cca160fc7497fae42e2d56c6c4ad0401979))
* **sync:** keep Codex notes another project's run rendered ([#23](https://github.com/davisbuilds/engram/issues/23)) ([8f40b34](https://github.com/davisbuilds/engram/commit/8f40b3455dcb5841a2510d3fd01f02fb5d9095a9))

## [0.2.0](https://github.com/davisbuilds/engram/compare/v0.1.0...v0.2.0) (2026-09-26)


### Features

* **reconcile:** on-demand cross-harness enricher command ([#9](https://github.com/davisbuilds/engram/issues/9)) ([5781acf](https://github.com/davisbuilds/engram/commit/5781acf98aa02ebf6fb7c19afc41646bda489bc8))
* **sync:** self-documenting MEMORY.md header ([#10](https://github.com/davisbuilds/engram/issues/10)) ([d1a97a5](https://github.com/davisbuilds/engram/commit/d1a97a57c98de264cd2408527a17113258a3b68a))


### Bug Fixes

* harden curate parsing, CLI flags and Codex import ([#20](https://github.com/davisbuilds/engram/issues/20)) ([30f12db](https://github.com/davisbuilds/engram/commit/30f12dbf6e38f414a2cc5a69a633daa42965193d))
* **import:** never silently re-scope a memory from live-filesystem state ([#11](https://github.com/davisbuilds/engram/issues/11)) ([62ab51b](https://github.com/davisbuilds/engram/commit/62ab51b5c47bca345abfbf1190a71803738e5e99))
* **import:** stop provenance-only differences conflicting; explain conflicts; add --refresh ([#17](https://github.com/davisbuilds/engram/issues/17)) ([b382938](https://github.com/davisbuilds/engram/commit/b3829382387b77bcf2efaf2453930b7974cc48f6))
* stop tests and sync from deleting or overwriting memory ([#19](https://github.com/davisbuilds/engram/issues/19)) ([93a1fab](https://github.com/davisbuilds/engram/commit/93a1faba4ba134f7598f67a06fb5a23e18353f31))
