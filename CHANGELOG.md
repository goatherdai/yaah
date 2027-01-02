# Changelog

## [0.295.18](https://github.com/goatherdai/yaah/compare/v0.295.17...v0.295.18) (2027-01-02)


### Code Refactoring

* assess and tame the remaining process-wide ambient globals (yaah-ioke) ([#1197](https://github.com/goatherdai/yaah/issues/1197)) ([4fc0cd3](https://github.com/goatherdai/yaah/commit/4fc0cd3e3b6e65ef73a9e5d627c59bff8d738307))

## [0.295.17](https://github.com/goatherdai/yaah/compare/v0.295.16...v0.295.17) (2027-01-02)


### Code Refactoring

* **subagent:** remove process-global role registry, thread explicit RoleRegistry (F6) ([#1195](https://github.com/goatherdai/yaah/issues/1195)) ([9fcb0c1](https://github.com/goatherdai/yaah/commit/9fcb0c17e4c8258d66c9dd46db75bbfcb7a0641b))

## [0.295.16](https://github.com/goatherdai/yaah/compare/v0.295.15...v0.295.16) (2027-01-02)


### Code Refactoring

* **agent:** split Loop into immutable assembly and per-run state (F2) ([#1192](https://github.com/goatherdai/yaah/issues/1192)) ([c799b53](https://github.com/goatherdai/yaah/commit/c799b53a1de30286b0a4e7fb190234654a91f43a))
* **jobs:** explicit SubAgentRun/SubAgentResult contract replaces context-carried sub-agent I/O (F3) ([#1194](https://github.com/goatherdai/yaah/issues/1194)) ([c7f9a7e](https://github.com/goatherdai/yaah/commit/c7f9a7e188f31931372aff3505800ca5fec4cec6))
* **subagent:** thread per-session role registry; drop the cross-session union ([#1190](https://github.com/goatherdai/yaah/issues/1190)) ([a091a05](https://github.com/goatherdai/yaah/commit/a091a0545756d3b9463de46c3943df96a3281252))
* **tools:** single-source tool capabilities and fail-closed danger (F4) ([#1193](https://github.com/goatherdai/yaah/issues/1193)) ([3927cf3](https://github.com/goatherdai/yaah/commit/3927cf3525f952e0a758793836f665017abc3f15))

## [0.295.15](https://github.com/goatherdai/yaah/compare/v0.295.14...v0.295.15) (2027-01-01)


### Documentation

* **parity:** document engine as the unenforced application-service root (yaah-pb08) ([#1187](https://github.com/goatherdai/yaah/issues/1187)) ([9f7fc4f](https://github.com/goatherdai/yaah/commit/9f7fc4f048e72284ea5d4130316052f36372438f))

## [0.295.14](https://github.com/goatherdai/yaah/compare/v0.295.13...v0.295.14) (2027-01-01)


### Code Refactoring

* unify session ports behind engine.Session + capability interfaces (yaah-q5ve P3) ([#1185](https://github.com/goatherdai/yaah/issues/1185)) ([7e979bd](https://github.com/goatherdai/yaah/commit/7e979bde10e20e35096bd8b3fa40cd54f45c6969))

## [0.295.13](https://github.com/goatherdai/yaah/compare/v0.295.12...v0.295.13) (2027-01-01)


### Code Refactoring

* move agentSession into internal/engine (yaah-q5ve) ([#1183](https://github.com/goatherdai/yaah/issues/1183)) ([57e77c5](https://github.com/goatherdai/yaah/commit/57e77c5d9c1eb4a649847d3b4d8133cd4ccf980c))

## [0.295.12](https://github.com/goatherdai/yaah/compare/v0.295.11...v0.295.12) (2027-01-01)


### Code Refactoring

* extract the session event buffer into engine.EventBuffer (yaah-q5ve phase 1) ([#1181](https://github.com/goatherdai/yaah/issues/1181)) ([5ea4f4c](https://github.com/goatherdai/yaah/commit/5ea4f4cd6bd84c0e8ad325d76679767f94c5c0a5))

## [0.295.11](https://github.com/goatherdai/yaah/compare/v0.295.10...v0.295.11) (2027-01-01)


### Code Refactoring

* extract provider/model resolution into internal/engine (yaah-q5ve phase 0) ([#1179](https://github.com/goatherdai/yaah/issues/1179)) ([de7736d](https://github.com/goatherdai/yaah/commit/de7736df24d6f81d0aeeca2146bf39a862023f8b))

## [0.295.10](https://github.com/goatherdai/yaah/compare/v0.295.9...v0.295.10) (2027-01-01)


### Code Refactoring

* runner no longer opens the trace store (yaah-jft9 part 5b) ([#1177](https://github.com/goatherdai/yaah/issues/1177)) ([ebe27a6](https://github.com/goatherdai/yaah/commit/ebe27a6be43a8eedf6ca89de7a4eed9e8357d90e))

## [0.295.9](https://github.com/goatherdai/yaah/compare/v0.295.8...v0.295.9) (2027-01-01)


### Code Refactoring

* encapsulate tool registry and question-tool wiring (yaah-995) ([#1174](https://github.com/goatherdai/yaah/issues/1174)) ([1dd73e4](https://github.com/goatherdai/yaah/commit/1dd73e48b4044d439a97f47d191c24a5d32c2308))
* move embedding-model clients out of memory into internal/embedding (yaah-1100) ([#1175](https://github.com/goatherdai/yaah/issues/1175)) ([925b062](https://github.com/goatherdai/yaah/commit/925b062ac103a87f69fd0a07f27a80a1c0bf1062))

## [0.295.8](https://github.com/goatherdai/yaah/compare/v0.295.7...v0.295.8) (2027-01-01)


### Code Refactoring

* extract permission-rule vocabulary to a leaf package (yaah-mfl0) ([#1172](https://github.com/goatherdai/yaah/issues/1172)) ([8450576](https://github.com/goatherdai/yaah/commit/845057642a15f7753ee8458dbcbc61686566e2b4))

## [0.295.7](https://github.com/goatherdai/yaah/compare/v0.295.6...v0.295.7) (2027-01-01)


### Code Refactoring

* providers no longer imports config for model discovery (yaah-k08m) ([#1171](https://github.com/goatherdai/yaah/issues/1171)) ([89204c9](https://github.com/goatherdai/yaah/commit/89204c91f64b49f9138342f434645644af03211f))
* the pipeline no longer opens the trace store (yaah-jft9) ([#1169](https://github.com/goatherdai/yaah/issues/1169)) ([1393231](https://github.com/goatherdai/yaah/commit/1393231d5bad5071ca4021f4e8e1247f8db43c8c))

## [0.295.6](https://github.com/goatherdai/yaah/compare/v0.295.5...v0.295.6) (2026-12-30)


### Code Refactoring

* the engine loop no longer touches the terminal (yaah-jft9) ([#1167](https://github.com/goatherdai/yaah/issues/1167)) ([f8efb9f](https://github.com/goatherdai/yaah/commit/f8efb9f745b847953de654dfc7c43e9189bf7bb8))

## [0.295.5](https://github.com/goatherdai/yaah/compare/v0.295.4...v0.295.5) (2026-12-30)


### Tests

* hold the satisfied rows of the layer matrix and the leaf packages (yaah-jft9) ([#1165](https://github.com/goatherdai/yaah/issues/1165)) ([22d0211](https://github.com/goatherdai/yaah/commit/22d0211bff0fa94f514cb4df18ba38e2b98ec10d))

## [0.295.4](https://github.com/goatherdai/yaah/compare/v0.295.3...v0.295.4) (2026-12-30)


### Code Refactoring

* config no longer imports agent/budget for the iteration ceiling (yaah-jft9) ([#1162](https://github.com/goatherdai/yaah/issues/1162)) ([beaa9c5](https://github.com/goatherdai/yaah/commit/beaa9c5e3ccf50e59d1f7fb33546ae433ba6db6f))
* config no longer imports the trace store (yaah-jft9) ([#1163](https://github.com/goatherdai/yaah/issues/1163)) ([dce4c2d](https://github.com/goatherdai/yaah/commit/dce4c2db0769316e5f5b0f18d2053cf18589f106))
* control no longer imports the tool surface for the question types (yaah-jft9) ([#1160](https://github.com/goatherdai/yaah/issues/1160)) ([76e6700](https://github.com/goatherdai/yaah/commit/76e6700fe3d1d08e4a1d3ad6f5ff063699e3a374))
* one owner for home-directory resolution (yaah-jft9) ([#1158](https://github.com/goatherdai/yaah/issues/1158)) ([c520f48](https://github.com/goatherdai/yaah/commit/c520f48d4d59b2e033f1565457677cc11e7e944d))
* pipeline and workflow discovery no longer import config (yaah-jft9) ([#1161](https://github.com/goatherdai/yaah/issues/1161)) ([f0386f8](https://github.com/goatherdai/yaah/commit/f0386f85e52d77adb99f1eb7e08d847950354ab5))


### Tests

* allow-list the internal packages config may import (yaah-jft9) ([#1164](https://github.com/goatherdai/yaah/issues/1164)) ([a895c25](https://github.com/goatherdai/yaah/commit/a895c25c5997da543def776f787c1b918fc04342))

## [0.295.3](https://github.com/goatherdai/yaah/compare/v0.295.2...v0.295.3) (2026-12-29)


### Code Refactoring

* cut observability→providers and memory→observability; capability-gate cache_control (yaah-999) ([#1156](https://github.com/goatherdai/yaah/issues/1156)) ([1dabe93](https://github.com/goatherdai/yaah/commit/1dabe9300c524c67c6177a53a72342b5ac293a28))

## [0.295.2](https://github.com/goatherdai/yaah/compare/v0.295.1...v0.295.2) (2026-12-28)


### Code Refactoring

* phase-split startRetainedRun into named phases (yaah-9jbj) ([#1151](https://github.com/goatherdai/yaah/issues/1151)) ([be15cca](https://github.com/goatherdai/yaah/commit/be15cca169f633bf671926f9897a581537434cec))

## [0.295.1](https://github.com/goatherdai/yaah/compare/v0.295.0...v0.295.1) (2026-12-28)


### Bug Fixes

* **usage:** report sub-agent usage live and restore cached row ([#1148](https://github.com/goatherdai/yaah/issues/1148)) ([047dd10](https://github.com/goatherdai/yaah/commit/047dd10ae0d785d594c8cb0b9d7efd5a38a0c670))


### Code Refactoring

* split the composition-root god files (trace, doctor checks, workflow render, dispatch) ([#1150](https://github.com/goatherdai/yaah/issues/1150)) ([853d6c6](https://github.com/goatherdai/yaah/commit/853d6c6f0c0b9e798f6a0a9a64f881c8a10b482b))

## [0.295.0](https://github.com/goatherdai/yaah/compare/v0.294.0...v0.295.0) (2026-12-28)


### Features

* **usage:** publish live context and token usage ([#1146](https://github.com/goatherdai/yaah/issues/1146)) ([f4faedd](https://github.com/goatherdai/yaah/commit/f4faedd788d2f26b00f98277e54e3e31ff9c8a95))
* **workspace:** add remote yate session substrate (workspace.backend: remote) ([#1145](https://github.com/goatherdai/yaah/issues/1145)) ([c885828](https://github.com/goatherdai/yaah/commit/c8858285269429f6c38f8902467a13f478adbafd))

## [0.294.0](https://github.com/goatherdai/yaah/compare/v0.293.0...v0.294.0) (2026-12-27)


### Features

* **desktop,acp:** queue steer and follow-up messages with Send now, Steer and Cancel ([#1142](https://github.com/goatherdai/yaah/issues/1142)) ([570bb2f](https://github.com/goatherdai/yaah/commit/570bb2f9b36c1ddb9acab649d0fd1340696e869a))


### Bug Fixes

* **desktop:** confirm Reload from disk in-app instead of window.confirm ([#1140](https://github.com/goatherdai/yaah/issues/1140)) ([651e3ed](https://github.com/goatherdai/yaah/commit/651e3eda2fee019fca8f28e7e1b5051f3a39923a))

## [0.293.0](https://github.com/goatherdai/yaah/compare/v0.292.0...v0.293.0) (2026-12-27)


### Features

* **desktop:** generate Wails bindings with wails3 CLI ([#1138](https://github.com/goatherdai/yaah/issues/1138)) ([4642d4f](https://github.com/goatherdai/yaah/commit/4642d4ff3f99b2ed1d4d122a2b0accb8ca8d74ac))

## [0.292.0](https://github.com/goatherdai/yaah/compare/v0.291.0...v0.292.0) (2026-12-23)


### Features

* **desktop:** rework the settings dialog into Agents, selects, and per-provider credentials ([#1136](https://github.com/goatherdai/yaah/issues/1136)) ([df90cb0](https://github.com/goatherdai/yaah/commit/df90cb0926220237a48d73336aabce5a470a2c3d))

## [0.291.0](https://github.com/goatherdai/yaah/compare/v0.290.0...v0.291.0) (2026-12-23)


### Features

* **desktop:** theme surfaces, transcript card summaries, and the activity line ([#1134](https://github.com/goatherdai/yaah/issues/1134)) ([2ab8e78](https://github.com/goatherdai/yaah/commit/2ab8e7856d4fa24cc72a1e0bdd0d3532708a7c2f))

## [0.290.0](https://github.com/goatherdai/yaah/compare/v0.289.0...v0.290.0) (2026-12-22)


### Features

* **desktop:** Tasks panel, transcript polish, and themed chrome ([#1132](https://github.com/goatherdai/yaah/issues/1132)) ([871b459](https://github.com/goatherdai/yaah/commit/871b4596fa22378ae58c0233e01e918fec608ffb))

## [0.289.0](https://github.com/goatherdai/yaah/compare/v0.288.0...v0.289.0) (2026-12-22)


### Features

* provider resilience, persisted circuit breaker, and structural command gating ([#1129](https://github.com/goatherdai/yaah/issues/1129)) ([1a82dfd](https://github.com/goatherdai/yaah/commit/1a82dfd628ae49bae00f89d0f0946ca870f667ae))


### Bug Fixes

* **agent:** drop duplicate tool_use turns during orphan repair ([#1130](https://github.com/goatherdai/yaah/issues/1130)) ([abcbcf4](https://github.com/goatherdai/yaah/commit/abcbcf409f653ae1ac84700e6bca679610b7700d))

## [0.288.0](https://github.com/goatherdai/yaah/compare/v0.287.0...v0.288.0) (2026-12-21)


### Features

* **desktop:** add activity line and multipage settings ([#1127](https://github.com/goatherdai/yaah/issues/1127)) ([24703cc](https://github.com/goatherdai/yaah/commit/24703cc6bf066f67b34ab20a97afd5afd3f171f9))

## [0.287.0](https://github.com/goatherdai/yaah/compare/v0.286.0...v0.287.0) (2026-12-21)


### Features

* remove MCP serving service ([#1126](https://github.com/goatherdai/yaah/issues/1126)) ([560725a](https://github.com/goatherdai/yaah/commit/560725a4e2bc8c3fe1a1907009a9b14d8d2b42b3))


### Bug Fixes

* **providers:** use provider-reported context windows to stop compaction thrash ([#1123](https://github.com/goatherdai/yaah/issues/1123)) ([b212a0b](https://github.com/goatherdai/yaah/commit/b212a0bfd8f2728fd8d731214698da54d1949878))

## [0.286.0](https://github.com/goatherdai/yaah/compare/v0.285.0...v0.286.0) (2026-12-21)


### Features

* **desktop:** theme-aware surfaces, selector polish, and UI fixes ([#1120](https://github.com/goatherdai/yaah/issues/1120)) ([fa5a891](https://github.com/goatherdai/yaah/commit/fa5a8915ffcfc853431c53c061aefab854d79b83))

## [0.285.0](https://github.com/goatherdai/yaah/compare/v0.284.0...v0.285.0) (2026-12-20)


### Features

* **desktop:** collapsible sidebar, grouped model picker, composer pills; ACP reasoning-effort axis ([#1118](https://github.com/goatherdai/yaah/issues/1118)) ([5d1d699](https://github.com/goatherdai/yaah/commit/5d1d699dd9dfc0d35da7c0597e7f3e71d82a70e5))

## [0.284.0](https://github.com/goatherdai/yaah/compare/v0.283.0...v0.284.0) (2026-12-20)


### Features

* **acp:** consolidate the ACP v1 surface — phases 4-7 + review fixes ([#1116](https://github.com/goatherdai/yaah/issues/1116)) ([a273c2f](https://github.com/goatherdai/yaah/commit/a273c2f569e145d2e94109dbd256becbd88a8764))

## [0.283.0](https://github.com/goatherdai/yaah/compare/v0.282.0...v0.283.0) (2026-12-20)


### Features

* **desktop:** colon command typeahead and app icons ([#1114](https://github.com/goatherdai/yaah/issues/1114)) ([3eb0530](https://github.com/goatherdai/yaah/commit/3eb05308ce9eca061dfd586ff78538b06dd26ac4))

## [0.282.0](https://github.com/goatherdai/yaah/compare/v0.281.0...v0.282.0) (2026-12-18)


### Features

* **desktop:** store provider keys in OS credential vault ([#1112](https://github.com/goatherdai/yaah/issues/1112)) ([9cb1813](https://github.com/goatherdai/yaah/commit/9cb18135845e04eafc3049bba59a2ea456df336a))

## [0.281.0](https://github.com/goatherdai/yaah/compare/v0.280.0...v0.281.0) (2026-12-18)


### Features

* **desktop:** ESLint/Prettier gates, transcript windowing, keyboard-first palette ([#1109](https://github.com/goatherdai/yaah/issues/1109)) ([a65c114](https://github.com/goatherdai/yaah/commit/a65c11473db6a1a73ecdc6bfc063adddee9fffdd))


### Code Refactoring

* **providers:** fail clearly instead of silently falling back ([#1110](https://github.com/goatherdai/yaah/issues/1110)) ([8bdd9e9](https://github.com/goatherdai/yaah/commit/8bdd9e98601c9c9fd758fe810d3ecff5ec99365b))

## [0.280.0](https://github.com/goatherdai/yaah/compare/v0.279.0...v0.280.0) (2026-12-17)


### Features

* **release:** ship desktop binaries and install them from the release scripts ([#1107](https://github.com/goatherdai/yaah/issues/1107)) ([0e9eb16](https://github.com/goatherdai/yaah/commit/0e9eb166676f1243abe040f099c96e2c3b219b07))

## [0.279.0](https://github.com/goatherdai/yaah/compare/v0.278.1...v0.279.0) (2026-12-17)


### Features

* **desktop:** componentize the frontend, derive view state, one CSS layer ([#1105](https://github.com/goatherdai/yaah/issues/1105)) ([485516d](https://github.com/goatherdai/yaah/commit/485516d4900197c4ec30894df1e7e77b2f146592))

## [0.278.1](https://github.com/goatherdai/yaah/compare/v0.278.0...v0.278.1) (2026-12-17)


### Code Refactoring

* **desktop:** focus the right rail on Info, Browser and Terminal ([#1103](https://github.com/goatherdai/yaah/issues/1103)) ([394aea0](https://github.com/goatherdai/yaah/commit/394aea023b4f786620c168a5eaddeb1f21e79bb7))

## [0.278.0](https://github.com/goatherdai/yaah/compare/v0.277.0...v0.278.0) (2026-12-16)


### Features

* **desktop:** UI polish (Radix Themes + lucide) and new-theme seed mode ([#1101](https://github.com/goatherdai/yaah/issues/1101)) ([3ad13df](https://github.com/goatherdai/yaah/commit/3ad13df8c7ea3553d55aa29391737710cc5f64d2))

## [0.277.0](https://github.com/goatherdai/yaah/compare/v0.276.0...v0.277.0) (2026-12-16)


### Features

* **desktop:** phase 3 tool panels, markdown rendering, and dockable layout ([#1099](https://github.com/goatherdai/yaah/issues/1099)) ([8d6f7c7](https://github.com/goatherdai/yaah/commit/8d6f7c77ced9bb4e4c1128027012dbdcdacde8ac))

## [0.276.0](https://github.com/goatherdai/yaah/compare/v0.275.0...v0.276.0) (2026-12-16)


### Features

* **desktop:** diff rendering and session search/delete ([#1097](https://github.com/goatherdai/yaah/issues/1097)) ([8bab6dd](https://github.com/goatherdai/yaah/commit/8bab6dda896032a4134297dfc9ab1b37d8a8ba2f))

## [0.275.0](https://github.com/goatherdai/yaah/compare/v0.274.0...v0.275.0) (2026-12-16)


### Features

* **desktop:** add typed ACP client and event normalization ([#1092](https://github.com/goatherdai/yaah/issues/1092)) ([23b6d54](https://github.com/goatherdai/yaah/commit/23b6d543bb5d3b8b0a07ff505bff8c57f12d864f))
* **desktop:** conversation UI — streaming, tools, approvals, elicitation ([#1094](https://github.com/goatherdai/yaah/issues/1094)) ([88db58b](https://github.com/goatherdai/yaah/commit/88db58b0e3c88827416ee3220cc160e02d59221e))

## [0.274.0](https://github.com/goatherdai/yaah/compare/v0.273.1...v0.274.0) (2026-12-16)


### Features

* **desktop:** Phase 0 toolchain and frontend foundation ([#1089](https://github.com/goatherdai/yaah/issues/1089)) ([0593cae](https://github.com/goatherdai/yaah/commit/0593caeead59413d7469e5ccca10e5295a6c6da2))
* **themes:** palette-to-theme generator (scripts/new-theme.sh) ([#1093](https://github.com/goatherdai/yaah/issues/1093)) ([c9905c1](https://github.com/goatherdai/yaah/commit/c9905c1c6b580f551724d18eb94bdff93bd2a796))

## [0.273.1](https://github.com/goatherdai/yaah/compare/v0.273.0...v0.273.1) (2026-12-16)


### Bug Fixes

* **tui:** conversation pane bottom band paints fill as cell background ([#1090](https://github.com/goatherdai/yaah/issues/1090)) ([73d36a7](https://github.com/goatherdai/yaah/commit/73d36a79afc250bb05a72c9a9e36ecdf4ef6cc00))

## [0.273.0](https://github.com/goatherdai/yaah/compare/v0.272.9...v0.273.0) (2026-12-08)


### Features

* reasoning-token persistence, approval-aware mode directive, 2026-12-07 three-way bench ([#1085](https://github.com/goatherdai/yaah/issues/1085)) ([e5f7ffa](https://github.com/goatherdai/yaah/commit/e5f7ffa6e11180401f459c2a77e5116295371164))

## [0.272.9](https://github.com/goatherdai/yaah/compare/v0.272.8...v0.272.9) (2026-12-08)


### Bug Fixes

* **compact:** honest note line in manual :compact REPL (yaah-qar8) ([#1083](https://github.com/goatherdai/yaah/issues/1083)) ([43fa956](https://github.com/goatherdai/yaah/commit/43fa9567f2335bf6060ef7a7fe19234998150b92))

## [0.272.8](https://github.com/goatherdai/yaah/compare/v0.272.7...v0.272.8) (2026-12-08)


### Code Refactoring

* **compaction:** strings-only leaf + one body renderer (yaah-k1og) ([#711](https://github.com/goatherdai/yaah/issues/711)) ([a2dbb09](https://github.com/goatherdai/yaah/commit/a2dbb09820997b9993fa2a559d3d764eb6ca00d7))

## [0.272.7](https://github.com/goatherdai/yaah/compare/v0.272.6...v0.272.7) (2026-12-08)


### Bug Fixes

* **events:** make the allEvents registry gate check every declared event (yaah-1628) ([#709](https://github.com/goatherdai/yaah/issues/709)) ([4da0cc5](https://github.com/goatherdai/yaah/commit/4da0cc5c80d8d6dbe99b6a62b8d129c64101252e))

## [0.272.6](https://github.com/goatherdai/yaah/compare/v0.272.5...v0.272.6) (2026-12-07)


### Bug Fixes

* **roles:** sweep report lanes + bash-only tester belt (yaah-8hc2, yaah-i04d) ([#707](https://github.com/goatherdai/yaah/issues/707)) ([91e9c36](https://github.com/goatherdai/yaah/commit/91e9c3641ca9c233108bb0d9a5110cdb6d9fc011))

## [0.272.5](https://github.com/goatherdai/yaah/compare/v0.272.4...v0.272.5) (2026-12-07)


### Bug Fixes

* **test:** hermetic workflow fixtures for dispatch worlds (yaah-18m6) ([#706](https://github.com/goatherdai/yaah/issues/706)) ([6595914](https://github.com/goatherdai/yaah/commit/6595914532cdbea8f7bd08553500098d8f6c9fd9))


### Code Refactoring

* **compaction:** one honest done-line home across surfaces (yaah-2q0c) ([#704](https://github.com/goatherdai/yaah/issues/704)) ([900c099](https://github.com/goatherdai/yaah/commit/900c0996f00ef2e7a558d46f8eb854547406bd08))

## [0.272.4](https://github.com/goatherdai/yaah/compare/v0.272.3...v0.272.4) (2026-12-07)


### Documentation

* sync yaah bleat guidance with v1.3.0 commit-on-write (yaah-36wp) ([#702](https://github.com/goatherdai/yaah/issues/702)) ([925a9f9](https://github.com/goatherdai/yaah/commit/925a9f95475a51d33d80f110ff578e5964f5a914))

## [0.272.3](https://github.com/goatherdai/yaah/compare/v0.272.2...v0.272.3) (2026-12-07)


### Bug Fixes

* **roles,runner:** tester dispatches report-only, dispatch-world-safe tests ([#700](https://github.com/goatherdai/yaah/issues/700)) ([ad6dd0c](https://github.com/goatherdai/yaah/commit/ad6dd0cb1b1be635d95853571444f207e6ce3a06))

## [0.272.2](https://github.com/goatherdai/yaah/compare/v0.272.1...v0.272.2) (2026-12-07)


### Bug Fixes

* **views:** render compaction as one honest tool event (yaah-auc6, yaah-28md) ([#698](https://github.com/goatherdai/yaah/issues/698)) ([f6f6f18](https://github.com/goatherdai/yaah/commit/f6f6f1884b4e1863bf96219b19a36dbcd1cea649))

## [0.272.1](https://github.com/goatherdai/yaah/compare/v0.272.0...v0.272.1) (2026-12-06)


### Bug Fixes

* dispatch scratch exclusion, review verdict diagnostics, power-verb anchoring ([#694](https://github.com/goatherdai/yaah/issues/694)) ([3fda9bc](https://github.com/goatherdai/yaah/commit/3fda9bc41e6b95b88e5672495da40b5640b2f961))

## [0.272.0](https://github.com/goatherdai/yaah/compare/v0.271.1...v0.272.0) (2026-12-06)


### Features

* **review_panel:** give the fold the sealed diff it is told to verify (yaah-xex7 Fix A + yaah-j2in) ([a3ed398](https://github.com/goatherdai/yaah/commit/a3ed39852da6a898619b9d7f8801cb936fb5ef13))
* **review_panel:** give the meta-reviewer the sealed diff it is told to verify (yaah-xex7 Fix A) ([d18d584](https://github.com/goatherdai/yaah/commit/d18d584128acd80fbd28f80386211ec99d04b96a))


### Bug Fixes

* **test:** make the runner-events duration pin coarse-clock-safe ([c1b4f36](https://github.com/goatherdai/yaah/commit/c1b4f3635f0afda80e28af48b1efe0da0c6530ae))
* **workflow:** give the panel fold the sealed diff in code-review-panel.yaml (yaah-j2in) ([219bf37](https://github.com/goatherdai/yaah/commit/219bf376feb909733cf468566eb4d850fc8f9fd9))


### Documentation

* bleat page — git-native issue tracking, cutover, and migration ([bd276b4](https://github.com/goatherdai/yaah/commit/bd276b4a6375e4cd61dcdd51728729a2fe4e946c))
* clarify the review budget — two review rounds, not two passes ([cd816ba](https://github.com/goatherdai/yaah/commit/cd816ba13ae7d66b56dd53c969bdad27fad31889))
* PR review policy — own panel at a two-pass budget, Robin disabled ([71f5592](https://github.com/goatherdai/yaah/commit/71f55928246214ecda9f3280ea4f0a574539fcae))

## [0.271.1](https://github.com/goatherdai/yaah/compare/v0.271.0...v0.271.1) (2026-12-06)


### Bug Fixes

* **tools:** belt-admit review_panel at its registration site (yaah-vmaz) ([47a7496](https://github.com/goatherdai/yaah/commit/47a74963dc1a623afb77f3dc2eb71a6f5d3294cf))
* **tools:** belt-admit review_panel at its registration site (yaah-vmaz) ([8e96696](https://github.com/goatherdai/yaah/commit/8e9669608dab67a3db4c9ef33dd094fbe2de37c8))

## [0.271.0](https://github.com/goatherdai/yaah/compare/v0.270.0...v0.271.0) (2026-12-06)


### Features

* **tools:** rename review to review_panel; sub-agent pane visibility for direct-runner dispatches ([e65e21b](https://github.com/goatherdai/yaah/commit/e65e21b2b0cb6566335788c2c1bfd51fec25f08b))
* **tools:** rename review to review_panel; surface direct-runner dispatches in the Subagents pane ([7bd9956](https://github.com/goatherdai/yaah/commit/7bd995624c41b777f45b83f712b2425b7828f8e6))


### Bug Fixes

* **runner:** rt-N events carry prompt and the model/world the dispatch resolves (Robin r1 on [#687](https://github.com/goatherdai/yaah/issues/687)) ([50ce918](https://github.com/goatherdai/yaah/commit/50ce91890b9a7ff3c138c3acd4e1584c33c011b9))


### CI / Build

* remove the Robin review workflow and config ([ed3e3a2](https://github.com/goatherdai/yaah/commit/ed3e3a28349b869944e3c92f49319aebd692ba80))

## [0.270.0](https://github.com/goatherdai/yaah/compare/v0.269.0...v0.270.0) (2026-12-06)


### Features

* **tools:** in-session review tool — one call, one folded verdict (yaah-waxn.9) ([1341665](https://github.com/goatherdai/yaah/commit/13416656409ab04a7338b6ea7e5d9f665e84c177))


### Bug Fixes

* **tools:** review tool bounds fan-out concurrency and meta timeout; test error branches (Robin r2 on [#684](https://github.com/goatherdai/yaah/issues/684)) ([8775c2a](https://github.com/goatherdai/yaah/commit/8775c2a1ceeaea6efcdb0810c0a6fda67582b6ed))

## [0.269.0](https://github.com/goatherdai/yaah/compare/v0.268.0...v0.269.0) (2026-12-06)


### Features

* **desktop:** Wails v3 shell scaffold — window, bridge service, React+Tailwind frontend (yaah-gtka.2) ([b53de9b](https://github.com/goatherdai/yaah/commit/b53de9b18c2a3489e6ba421d7d2265a11eb36f29))


### Bug Fixes

* **desktop:** Robin r1 on [#683](https://github.com/goatherdai/yaah/issues/683) — dead-sidecar restart, resolver coverage, ctx guard, README honesty ([6b7fe5b](https://github.com/goatherdai/yaah/commit/6b7fe5b1a7469bc746bcacb386c53339f7a23125))

## [0.268.0](https://github.com/goatherdai/yaah/compare/v0.267.1...v0.268.0) (2026-12-06)


### Features

* **workflow:** evidence-shaped review panel with deterministic gate ([#680](https://github.com/goatherdai/yaah/issues/680)) ([f4a08e3](https://github.com/goatherdai/yaah/commit/f4a08e3f93388664ac2013586dc91643d849271b))

## [0.267.1](https://github.com/goatherdai/yaah/compare/v0.267.0...v0.267.1) (2026-12-06)


### Bug Fixes

* **desktop:** Robin r1 — failPending deadlock, id collision, stderr, liveness, coverage (PR [#679](https://github.com/goatherdai/yaah/issues/679)) ([56ed463](https://github.com/goatherdai/yaah/commit/56ed46389f4039034c74bfb56d36ce31723443fb))

## [0.267.0](https://github.com/goatherdai/yaah/compare/v0.266.1...v0.267.0) (2026-12-06)


### Features

* **runner:** ignored-file revert parity for owned worktrees (yaah-04fp) ([#676](https://github.com/goatherdai/yaah/issues/676)) ([9101c2c](https://github.com/goatherdai/yaah/commit/9101c2c6ecd976be2cfb67b909241357c5629e67))

## [0.266.1](https://github.com/goatherdai/yaah/compare/v0.266.0...v0.266.1) (2026-12-05)


### Bug Fixes

* **webtools:** bound JSON pretty-print, qualify spill claims (Robin r1) ([86340d2](https://github.com/goatherdai/yaah/commit/86340d20e47256c679f5f4914fd46f80fc507ce9))
* **webtools:** charset gate — transcode only declared or UTF-8-readable bodies (Robin r2) ([84efa97](https://github.com/goatherdai/yaah/commit/84efa979d33a7c42e48636aca3ac462f7ac8ee01))
* **webtools:** declared-charset-only transcoding, honest 2 MiB raw cap (Robin r3) ([3fdfad5](https://github.com/goatherdai/yaah/commit/3fdfad5a134a173fc35b9c1973de4b6a574258e6))
* **webtools:** large-page spill paging, http charset+JSON polish, taxobox fixture ([dc851ad](https://github.com/goatherdai/yaah/commit/dc851ad689b619f49c4510a0e066c949ed295c3f))
* **webtools:** large-page spill paging, http charset+JSON polish, taxobox fixture ([bea7928](https://github.com/goatherdai/yaah/commit/bea79283a1fa566eeabcbfeb0d71b9ee5248358b))

## [0.266.0](https://github.com/goatherdai/yaah/compare/v0.265.1...v0.266.0) (2026-12-05)


### Features

* **trace:** write tool declarations at call start — intent before outcome (yaah-4nsi) ([#673](https://github.com/goatherdai/yaah/issues/673)) ([1b45242](https://github.com/goatherdai/yaah/commit/1b45242de9f2e4c2b986e1c02ae19d6aff90ace2))


### Bug Fixes

* **webtools:** Robin review fixes from [#669](https://github.com/goatherdai/yaah/issues/669) — pre/table text, Retry-After overflow, headerless HTML, test races ([#672](https://github.com/goatherdai/yaah/issues/672)) ([3489b7a](https://github.com/goatherdai/yaah/commit/3489b7ac1a20398097a699ff9828cd6cd1419ded))

## [0.265.1](https://github.com/goatherdai/yaah/compare/v0.265.0...v0.265.1) (2026-12-05)


### Code Refactoring

* **dispatch:** rename delegate supervise: → revertable:, supervisor tool → scope_ops ([#668](https://github.com/goatherdai/yaah/issues/668)) ([19369b3](https://github.com/goatherdai/yaah/commit/19369b3b0dcbf2f06b457bb2a660bb6327f4d152))

## [0.265.0](https://github.com/goatherdai/yaah/compare/v0.264.0...v0.265.0) (2026-12-05)


### Features

* **webtools:** first-rate fetch layer — UA, charset, retry hygiene + readability-to-markdown pipeline (yaah-ga0o.1, yaah-ga0o.3) ([#669](https://github.com/goatherdai/yaah/issues/669)) ([7cf5d1f](https://github.com/goatherdai/yaah/commit/7cf5d1fbb13b77209568c9145fcc5a05f6bc9b5f))

## [0.264.0](https://github.com/goatherdai/yaah/compare/v0.263.0...v0.264.0) (2026-12-05)


### Features

* **supervision:** auto-release batch rule routing when the last worker finishes (yaah-e5ef) ([#666](https://github.com/goatherdai/yaah/issues/666)) ([a317218](https://github.com/goatherdai/yaah/commit/a317218893578fd8e8449e155489cbf4f3543c5a))

## [0.263.0](https://github.com/goatherdai/yaah/compare/v0.262.1...v0.263.0) (2026-12-05)


### Features

* **proposal:** residue ledger on eviction + read-only residue surface (yaah-8esy PR-B) ([#664](https://github.com/goatherdai/yaah/issues/664)) ([7121612](https://github.com/goatherdai/yaah/commit/71216124488fd69906736e729d75dd977f1f8b45))

## [0.262.1](https://github.com/goatherdai/yaah/compare/v0.262.0...v0.262.1) (2026-12-04)


### Bug Fixes

* **proposal:** residue lifecycle — reclaimable stranded teardown, janitor artifact coverage (yaah-8esy PR-A) ([#662](https://github.com/goatherdai/yaah/issues/662)) ([d828724](https://github.com/goatherdai/yaah/commit/d828724a6f2d1b3ba822f5285233ee1e1b27c086))

## [0.262.0](https://github.com/goatherdai/yaah/compare/v0.261.1...v0.262.0) (2026-12-04)


### Features

* **proposal:** diff paging, compact list, conflict divergence window — report-paging honesty (yaah-9w01) ([#658](https://github.com/goatherdai/yaah/issues/658)) ([4339b94](https://github.com/goatherdai/yaah/commit/4339b9486605f24f37f06dd928a00980093941ad))


### Bug Fixes

* **proposal:** envelope honesty — selectability narrowing, container predicate, compact survival (yaah-lwkz) ([#661](https://github.com/goatherdai/yaah/issues/661)) ([83cd18d](https://github.com/goatherdai/yaah/commit/83cd18d78843e7d05afacc1a99a6e1b48718846d))
* **tui:** render delegate as a standard tool block ([#659](https://github.com/goatherdai/yaah/issues/659)) ([4eba05f](https://github.com/goatherdai/yaah/commit/4eba05f5d9b225d69118287ca844e6d9c4bf26d8))

## [0.261.1](https://github.com/goatherdai/yaah/compare/v0.261.0...v0.261.1) (2026-12-04)


### Bug Fixes

* **providers:** parallel model discovery with bounded concurrency and a shared 5s budget ([#654](https://github.com/goatherdai/yaah/issues/654)) ([678e053](https://github.com/goatherdai/yaah/commit/678e0538d5ec2ef5873b316f4fde811a43c0192a))

## [0.261.0](https://github.com/goatherdai/yaah/compare/v0.260.1...v0.261.0) (2026-12-04)


### Features

* **acpclient:** drive external ACP agents as subagent/workflow backends ([#453](https://github.com/goatherdai/yaah/issues/453)) ([0e9ac14](https://github.com/goatherdai/yaah/commit/0e9ac144ef132748869c3af340bbac44308f1e31))
* **agent:** persist a structured tool outcome; TUI resume renders from it, never from text (yaah-77f1 slice B, child 3) ([#473](https://github.com/goatherdai/yaah/issues/473)) ([4c0f31b](https://github.com/goatherdai/yaah/commit/4c0f31bad09b5458a340252bff3b02df3a5c93cd))
* **agent:** recover tool panics, publish start+end for calls the engine never runs, stamp turn id on tool events (yaah-77f1 slice B, child 7) ([#492](https://github.com/goatherdai/yaah/issues/492)) ([8c5d799](https://github.com/goatherdai/yaah/commit/8c5d7992019665fdc8baca3ee093ca6daf7cafad))
* **control:** expire the continue prompt when the asker stops waiting (yaah-3p8y) ([#603](https://github.com/goatherdai/yaah/issues/603)) ([835f531](https://github.com/goatherdai/yaah/commit/835f5315383cb708a90925f1f6b97800014b79d2))
* **coop:** worker-to-worker relay for the CooperBench coop arm (yaah-cny5) ([#589](https://github.com/goatherdai/yaah/issues/589)) ([df311c6](https://github.com/goatherdai/yaah/commit/df311c6045408068cd2468f7b99e8fd6f8df864a))
* **delegate:** seed a dispatch worktree at a named ref (yaah-witj increment B) ([#428](https://github.com/goatherdai/yaah/issues/428)) ([baaf75f](https://github.com/goatherdai/yaah/commit/baaf75fefee11889cde16c5295745ff37c5abcb1))
* **deps:** bump goatherd-kernel to the tagged v0.22.0 ([816e379](https://github.com/goatherdai/yaah/commit/816e379d9b9ac48b5a7f089afccbcb6a3d84d482))
* **deps:** bump goatherd-kernel to the tagged v0.22.0 ([ef32622](https://github.com/goatherdai/yaah/commit/ef326229a0f3f88dcfb33c14732b91a96e19aff5))
* **dispatch:** per-attempt evidence and dispatch-boundary retry (yaah-i5k8, yaah-dgkh) ([#369](https://github.com/goatherdai/yaah/issues/369)) ([d2a5c6a](https://github.com/goatherdai/yaah/commit/d2a5c6a65800707e12ab2c3efd42707c6e80c272))
* **dispatch:** per-dispatch work-unit routing ([#511](https://github.com/goatherdai/yaah/issues/511)) ([0bee88d](https://github.com/goatherdai/yaah/commit/0bee88db7e42a66b74281fd28c12be8000b16d03))
* **dispatch:** recover work when proposal sealing fails ([#396](https://github.com/goatherdai/yaah/issues/396)) ([efe9f53](https://github.com/goatherdai/yaah/commit/efe9f53848433df4bc8e73a7f3e450228eaa64ad))
* **dispatch:** report-lane timeout recovery — deadline partials, 1800s cap, continue_from (yaah-szyp) ([#648](https://github.com/goatherdai/yaah/issues/648)) ([04505e0](https://github.com/goatherdai/yaah/commit/04505e0c15e3cba7708b6dc215875e9528ae6e95))
* **dispatch:** work units target named and discovered repos ([#519](https://github.com/goatherdai/yaah/issues/519)) ([30f4204](https://github.com/goatherdai/yaah/commit/30f42047eb7758a4bcf45550128a0089f6449605))
* **dispatch:** work-unit root worktrees for subagent dispatch ([#508](https://github.com/goatherdai/yaah/issues/508)) ([aaeaeeb](https://github.com/goatherdai/yaah/commit/aaeaeebf932c7b0fcfea251641b4b51ab7d5ef2d))
* **janitor:** reclamation mode (`janitor run`) + doctor integration (J2+J3) ([4adf06e](https://github.com/goatherdai/yaah/commit/4adf06e4d01e8755d44b423994523007f6635670))
* **janitor:** reclamation mode (`janitor run`) + doctor integration (J2+J3) ([5b06351](https://github.com/goatherdai/yaah/commit/5b06351552181c38fb1e6fd185f1c8692dd53403))
* **janitor:** residue classifier + `yaah janitor scan` (J1, read-only) ([a90d16e](https://github.com/goatherdai/yaah/commit/a90d16e117f4e789ad6394270a1049e7774d1fea))
* **janitor:** residue classifier + `yaah janitor scan` (J1, read-only) ([7ff18bd](https://github.com/goatherdai/yaah/commit/7ff18bd93d7843ffc03c92e4e034151e437d1376))
* **memory:** archive compaction-dropped rows for resume scrollback parity (yaah-mxly) ([#604](https://github.com/goatherdai/yaah/issues/604)) ([ba61a7e](https://github.com/goatherdai/yaah/commit/ba61a7eeb069feca60f13e87c6ac2d2c3ec8a6ae))
* **output:** raw spool files + honest truncation notices (yaah-vw1v) ([#420](https://github.com/goatherdai/yaah/issues/420)) ([c083525](https://github.com/goatherdai/yaah/commit/c083525931f7444111778457cc61c61ac7e28e6f))
* **parity:** TUI :roles/:login/:logout/:mcp handlers + REPL /model (yaah-n8n8, yaah-3ngx) ([#463](https://github.com/goatherdai/yaah/issues/463)) ([b17a3be](https://github.com/goatherdai/yaah/commit/b17a3be5b9b81240eeb8cd8cd93906c53923b404))
* **providers:** refresh models.dev snapshot to resolve GLM-5.4 context window ([#402](https://github.com/goatherdai/yaah/issues/402)) ([25c92ee](https://github.com/goatherdai/yaah/commit/25c92ee783e7699e53945404a77be1dbc4e9d8e2))
* **pubsub:** per-subscriber stats; settle teardown ownership ([1b3896f](https://github.com/goatherdai/yaah/commit/1b3896fc26f95df5061490ce480c69d0a34a8d48))
* **reports:** paged lazy retrieval for dispatch reports (yaah-okcl) ([#419](https://github.com/goatherdai/yaah/issues/419)) ([eec636a](https://github.com/goatherdai/yaah/commit/eec636a8fa6c76bfc1af39c3bb027fc356fde897))
* supervision live-redirect/revert, dispatch seal fix, dep bump, beads init, and in-session mcp tool (yaah-8gxg, yaah-1050.1.3, yaah-981, yaah-skzs) ([#398](https://github.com/goatherdai/yaah/issues/398)) ([2414598](https://github.com/goatherdai/yaah/commit/241459843fad6e1d302dbea40b9e7c3303b663aa))
* **supervision:** Batch tick engine with the shared rules/policy arbiter (yaah-3l34) ([#409](https://github.com/goatherdai/yaah/issues/409)) ([33814e4](https://github.com/goatherdai/yaah/commit/33814e4dc213cab3cbed546eb3231d36a7d4532d))
* **supervision:** budgeted snapshot renderer and locked v1 meta-agent prompt (yaah-wego) ([#407](https://github.com/goatherdai/yaah/issues/407)) ([a857998](https://github.com/goatherdai/yaah/commit/a85799822fee28b0fca2a0d6ff637c1edfb422da))
* **supervision:** decision types and snapshot fields for the supervisor policy (yaah-k0x1) ([#405](https://github.com/goatherdai/yaah/issues/405)) ([ed896ac](https://github.com/goatherdai/yaah/commit/ed896ac51634972e7692c6a201656de75cee6f75))
* **supervision:** intervention records in the dispatch envelope (yaah-vaxv) ([#415](https://github.com/goatherdai/yaah/issues/415)) ([ac7be68](https://github.com/goatherdai/yaah/commit/ac7be68a4aecd6c53749ff881ab036dd0a29079d))
* **supervision:** per-role shell-command allowlist for the blocking sub-agent guard ([#340](https://github.com/goatherdai/yaah/issues/340)) ([4fc4552](https://github.com/goatherdai/yaah/commit/4fc455298e0353dc0df98590758581ba89c2632e))
* **supervision:** read-only per-agent effect snapshot (yaah-1050.1.1) ([#389](https://github.com/goatherdai/yaah/issues/389)) ([d880f68](https://github.com/goatherdai/yaah/commit/d880f684e4afc43df1de993359d27e79af2d7e08))
* **supervision:** revert by construction for supervised dispatches (yaah-ugtl) ([#411](https://github.com/goatherdai/yaah/issues/411)) ([b9edc87](https://github.com/goatherdai/yaah/commit/b9edc876999e42d1828a2e90006313e099aee813))
* **supervision:** supervise tool consuming the Batch arbiter (yaah-fy28) ([#412](https://github.com/goatherdai/yaah/issues/412)) ([cc1dc6a](https://github.com/goatherdai/yaah/commit/cc1dc6ae5e59afe3606eb659c57ab649680efa6e))
* **supervision:** supervisor policy config + headless decider (yaah-0nbb) ([#417](https://github.com/goatherdai/yaah/issues/417)) ([326799f](https://github.com/goatherdai/yaah/commit/326799f872f87d45a285fb7223fdd4209bb821cc))
* **supervision:** tie the worktree settlement lane to the plan digest ([#356](https://github.com/goatherdai/yaah/issues/356)) ([6d484a1](https://github.com/goatherdai/yaah/commit/6d484a13f3c73c610035124d453779c8fa375c6d))
* **supervision:** unify jail + settlement authority behind a digest-citable PermissionPlan ([#353](https://github.com/goatherdai/yaah/issues/353)) ([9494cf1](https://github.com/goatherdai/yaah/commit/9494cf1dd65c3e15c1cd380c01974b86511e1d5e))
* **textclip:** single owner for UTF-8-safe bounded cuts ([#478](https://github.com/goatherdai/yaah/issues/478)) ([c01805a](https://github.com/goatherdai/yaah/commit/c01805a887180b55b37f4f5b2b4f3169c86e70ab))
* **themes:** port Dracula, Catppuccin Mocha/Latte, Nord, Gruvbox Dark ([#582](https://github.com/goatherdai/yaah/issues/582)) ([e36fd83](https://github.com/goatherdai/yaah/commit/e36fd837b24b92b899f7ad37943731aba7d1d177))
* **themes:** port Synthwave 84; rename eighties to default (yaah-b2sg) ([#597](https://github.com/goatherdai/yaah/issues/597)) ([0aee77e](https://github.com/goatherdai/yaah/commit/0aee77e57536543fce2af6e601c42cdd91b5fae3))
* **themes:** ship bundled themes/ folder with tokyo-night (yaah-jq51) ([#580](https://github.com/goatherdai/yaah/issues/580)) ([aeb6910](https://github.com/goatherdai/yaah/commit/aeb69101c810f9b9de34911ca061935cabba95b1))
* **todo:** session-scoped todo persistence with publish-on-attach and run-end reconciliation (yaah-dax8) ([#624](https://github.com/goatherdai/yaah/issues/624)) ([311d16b](https://github.com/goatherdai/yaah/commit/311d16b3c90ad2961396ff00856897bc6cb21c32))
* **tools:** require an explicit overwrite, stash the old bytes, accept if_digest ([#1675](https://github.com/goatherdai/yaah/issues/1675)) ([b6c68f4](https://github.com/goatherdai/yaah/commit/b6c68f48c9baad4cde993d53be8d62c96d53f102))
* trace backend config — shepherd_trace stanza + tracestore seam (Phase 2) ([71aab8d](https://github.com/goatherdai/yaah/commit/71aab8d155ae6bb8c5884ce18f3caca6c14ca015))
* trace backend config — shepherd_trace stanza + tracestore seam (Phase 2) ([6a2e849](https://github.com/goatherdai/yaah/commit/6a2e849c792428ea366b0564d192f8144a3d9ae7))
* **tui:** ~/.yaah/themes YAML loader with full colour surface (yaah-tjjk) ([#569](https://github.com/goatherdai/yaah/issues/569)) ([529c265](https://github.com/goatherdai/yaah/commit/529c265ee9816259631ce952bc577d1646f21c29))
* **tui:** activity-line seam, full-width prompt pin, framed conversation (yaah-1616.2) ([#522](https://github.com/goatherdai/yaah/issues/522)) ([06c8c44](https://github.com/goatherdai/yaah/commit/06c8c44b0bdfd91fdca5a5a33bd71aa0a6b9f3de))
* **tui:** adaptive render throttle and bounded event backpressure (yaah-30t6 T1) ([#437](https://github.com/goatherdai/yaah/issues/437)) ([5f3081e](https://github.com/goatherdai/yaah/commit/5f3081eb97222d90724482193637f164efd9953a))
* **tui:** compaction keeps scrollback and renders the summary card (yaah-i19k) ([#596](https://github.com/goatherdai/yaah/issues/596)) ([d88d819](https://github.com/goatherdai/yaah/commit/d88d8190802743d7e801081e43f597587fcd97e0))
* **tui:** conversation scrollbar — window-relative thumb over the painted rows (yaah-74ff.1) ([#465](https://github.com/goatherdai/yaah/issues/465)) ([f7c6729](https://github.com/goatherdai/yaah/commit/f7c67294abb32e165ac30c86b1889179614a1a16))
* **tui:** distinct icons and colors for every built-in tool (yaah-ubkc) ([#447](https://github.com/goatherdai/yaah/issues/447)) ([3e74254](https://github.com/goatherdai/yaah/commit/3e7425430f2fcbd273a9dba94f6fe2d43e7a744d))
* **tui:** drop zoom rung 4 — ladder is 0-3 (yaah-fhot) ([#635](https://github.com/goatherdai/yaah/issues/635)) ([11adb3a](https://github.com/goatherdai/yaah/commit/11adb3a0f29c7c5cb72bad66107a12e0e555d276))
* **tui:** fold version, embedding, and cwd into a 'yaah' info pane section (yaah-dqeu) ([#615](https://github.com/goatherdai/yaah/issues/615)) ([3fd1f05](https://github.com/goatherdai/yaah/commit/3fd1f05537c7afbe5dfabb29d0d0a3653391c1a7))
* **tui:** header padding row and a separator rule under the prompt pin ([#448](https://github.com/goatherdai/yaah/issues/448)) ([4cbd615](https://github.com/goatherdai/yaah/commit/4cbd6151cc6cd2d20505de524c27115371b17b72))
* **tui:** input-class rendering — watch fires and pending steer/follow-up rows ([#539](https://github.com/goatherdai/yaah/issues/539)) ([92ed17d](https://github.com/goatherdai/yaah/commit/92ed17d0d5f5521c941f24b460b14a37b7ef29d7))
* **tui:** live reasoning blocks from ThinkingEvent — Stage C (yaah-ztz5) ([#621](https://github.com/goatherdai/yaah/issues/621)) ([6acdc89](https://github.com/goatherdai/yaah/commit/6acdc898169d9d16ae0febd1074f0cd04977ecfc))
* **tui:** one-line delegate markers in the conversation (yaah-3j3r) ([#620](https://github.com/goatherdai/yaah/issues/620)) ([db4e09e](https://github.com/goatherdai/yaah/commit/db4e09edae7d861e1ce8ad4dd1dff3e0c873c895))
* **tui:** parallel-aware activity — the Tool overlay is derived from the in-flight set (yaah-77f1 child 5) ([#496](https://github.com/goatherdai/yaah/issues/496)) ([73a82e2](https://github.com/goatherdai/yaah/commit/73a82e23587c6cb9595029ad516f02cbcd850e0d))
* **tui:** per-block inspection — Ctrl+O toggles the block at the top of the view; expanded blocks show the full arguments (yaah-77f1 child 6) ([#497](https://github.com/goatherdai/yaah/issues/497)) ([81f3aa3](https://github.com/goatherdai/yaah/commit/81f3aa3c6f3ca2a0938cc14a202a7c23db535b97))
* **tui:** persist ui.zoom across sessions — Stage B of yaah-74ff ([#622](https://github.com/goatherdai/yaah/issues/622)) ([403440b](https://github.com/goatherdai/yaah/commit/403440b1e05463ed3f7d5d6a05e25d0dc6a40d2d))
* **tui:** reasoning as a tool-like block + info-pane zoom indicator (yaah-u8pf, yaah-p4p5) ([#632](https://github.com/goatherdai/yaah/issues/632)) ([37bda93](https://github.com/goatherdai/yaah/commit/37bda933b8319fe4a59d061315da36de5d0e5188))
* **tui:** remove the misshapen box-drawing border from expanded tool output ([#626](https://github.com/goatherdai/yaah/issues/626)) ([2ce5aec](https://github.com/goatherdai/yaah/commit/2ce5aec1f7b4767ffe142a64f1831eb86e469756))
* **tui:** render conversation history on session resume ([#373](https://github.com/goatherdai/yaah/issues/373)) ([54eeecf](https://github.com/goatherdai/yaah/commit/54eeecf6742af701b59a9c3a2ceba1473ebb2c5f))
* **tui:** run a workflow spec from :workflow run ([#350](https://github.com/goatherdai/yaah/issues/350)) ([e439eb2](https://github.com/goatherdai/yaah/commit/e439eb2d0ac5f3a9f15803e6dddbe8fdf08cbc2a))
* **tui:** stop UX — halt classification, Esc arming, stop echo, Ctrl-C dialog (yaah-ny97) ([#461](https://github.com/goatherdai/yaah/issues/461)) ([0c50ecf](https://github.com/goatherdai/yaah/commit/0c50ecf8ec40158691e012b2cba37364c0097933))
* **tui:** theme-derived default foregrounds — light surfaces render readable (yaah-mug9) ([#584](https://github.com/goatherdai/yaah/issues/584)) ([2028d89](https://github.com/goatherdai/yaah/commit/2028d8908a035b2231ed6f0945b78d77df5f0fed))
* **tui:** theme-driven conversation/surround backgrounds — black conversation, grey surround ([#545](https://github.com/goatherdai/yaah/issues/545)) ([e8abbff](https://github.com/goatherdai/yaah/commit/e8abbff2b0f5ce56b51010685ff715de35041f03))
* **tui:** themeable MCP tool label and tool detail colours (yaah-1616.8) ([#612](https://github.com/goatherdai/yaah/issues/612)) ([b9178ad](https://github.com/goatherdai/yaah/commit/b9178adbeec7d4fb11ca42de5d1203988e10c7d6))
* **tui:** transcript zoom ladder — :zoom + Ctrl+E/Y, levels 0-4 (yaah-k4y9) ([#617](https://github.com/goatherdai/yaah/issues/617)) ([bfe0590](https://github.com/goatherdai/yaah/commit/bfe059041f1a40271a8709cef361537fcc4aa968))
* **tui:** windowed transcript painting, incremental text appends, compaction stubs (yaah-30t6 T2) ([#439](https://github.com/goatherdai/yaah/issues/439)) ([7c0d494](https://github.com/goatherdai/yaah/commit/7c0d49427165df5d6376380e3cb73231f959bab5))
* **tui:** workflow runs render as a single tool line + dedicated Workflow pane (yaah-aez5) ([#577](https://github.com/goatherdai/yaah/issues/577)) ([d8739ad](https://github.com/goatherdai/yaah/commit/d8739ad0c323d6f8154006042ed068e923c82206))
* **tui:** zoom level 4 full tool results via structured spool seam — Stage D1 of yaah-74ff ([#625](https://github.com/goatherdai/yaah/issues/625)) ([f403a05](https://github.com/goatherdai/yaah/commit/f403a05f7553f1a32debcf252ca672a6f052fbdc))
* **workflow:** add review-fail repair to pr-from-bead (yaah-lsis) ([#640](https://github.com/goatherdai/yaah/issues/640)) ([0ccd7f4](https://github.com/goatherdai/yaah/commit/0ccd7f4c6251ac7a8149dd4b18c30945e335a68a))
* **workflow:** adversarial security suite for untrusted specs (yaah-0u0v.26) ([#1679](https://github.com/goatherdai/yaah/issues/1679)) ([4ec3dd7](https://github.com/goatherdai/yaah/commit/4ec3dd7467613ddcb898bd596a7085ca2c54fc23))
* **workflow:** architecture-review example with aspect fan-out and settle ([69afb56](https://github.com/goatherdai/yaah/commit/69afb56b6991676ccb7646a21df0de0db54c5085))
* **workflow:** architecture-review example with aspect fan-out and settle ([5b4d524](https://github.com/goatherdai/yaah/commit/5b4d524102a5a455017aa92e14bf2bec13fde269))
* **workflow:** authority and cost validation WF030-WF036 (yaah-0u0v.8) ([5b2ec3b](https://github.com/goatherdai/yaah/commit/5b2ec3bf550ab07ccd1d128f31a9867368084c23))
* **workflow:** call subworkflows with registry and depth limits (yaah-0u0v.23) ([#1669](https://github.com/goatherdai/yaah/issues/1669)) ([27b7617](https://github.com/goatherdai/yaah/commit/27b76179596a0be58bb5501b4f05935561f9ea59))
* **workflow:** deterministic scheduler core (yaah-0u0v.11) ([ef833bd](https://github.com/goatherdai/yaah/commit/ef833bd4e0776230a082a2959349178f0e3f323c))
* **workflow:** deterministic scheduler core (yaah-0u0v.11) ([160e7c0](https://github.com/goatherdai/yaah/commit/160e7c0edb1bd6751977409960a9783beb376708))
* **workflow:** durable workflow state and crash-safe resume (yaah-0u0v.16) ([#1653](https://github.com/goatherdai/yaah/issues/1653)) ([f4986f4](https://github.com/goatherdai/yaah/commit/f4986f483e154e794bbcdf672b7a894fab7acfbc))
* **workflow:** emit OTel spans and active-run metric (yaah-1558.2) ([#645](https://github.com/goatherdai/yaah/issues/645)) ([4b2c776](https://github.com/goatherdai/yaah/commit/4b2c7769aaa5f53d43c37e06a958358a3f7ba9e9))
* **workflow:** enforce per-node timeout in the scheduler ([#361](https://github.com/goatherdai/yaah/issues/361)) ([9077f01](https://github.com/goatherdai/yaah/commit/9077f0104778229b41c9c01d750771980b6cc4a6))
* **workflow:** fanout with join all and per-item failure (yaah-0u0v.14) ([#1650](https://github.com/goatherdai/yaah/issues/1650)) ([e0c38b6](https://github.com/goatherdai/yaah/commit/e0c38b6e5d9c1b1dcbe5256018a289daad001f09))
* **workflow:** gate node with deterministic assert and judge (yaah-0u0v.21) ([#1660](https://github.com/goatherdai/yaah/issues/1660)) ([bfd8441](https://github.com/goatherdai/yaah/commit/bfd8441cd41aa591fec895f2929c76fff63f102f))
* **workflow:** harness-friction trio — default artifact root, background workflow_run, door-side seed_from (yaah-f1ml, yaah-w0bd, yaah-lsis) ([#590](https://github.com/goatherdai/yaah/issues/590)) ([68ee42e](https://github.com/goatherdai/yaah/commit/68ee42e6aa1a140ff6118b6c066f4d6320d22d5f))
* **workflow:** join any and quorum with cooperative cancellation (yaah-0u0v.19) ([#1658](https://github.com/goatherdai/yaah/issues/1658)) ([b2e57f1](https://github.com/goatherdai/yaah/commit/b2e57f177b9a9f69d790c1d244e7514196b8a54b))
* **workflow:** loop, branch, and aggregate nodes (yaah-0u0v.15) ([#1652](https://github.com/goatherdai/yaah/issues/1652)) ([b500c74](https://github.com/goatherdai/yaah/commit/b500c744b359cb6e5834eca6dd5e6e26bbb2ad28))
* **workflow:** per-item fan-out diagrams, standalone proposal lane, prose-tolerant structured outputs ([#1666](https://github.com/goatherdai/yaah/issues/1666)) ([c99ed1b](https://github.com/goatherdai/yaah/commit/c99ed1b268d922f108488cd084066bfb516ee69d))
* **workflow:** proposal and settle nodes over the retained lane (yaah-0u0v.13) ([#1646](https://github.com/goatherdai/yaah/issues/1646)) ([75ee8bf](https://github.com/goatherdai/yaah/commit/75ee8bf49a0aaef20da3a9e516c1238bdc7c9e74))
* **workflow:** proposal linearity and settlement validation WF020-WF029 (yaah-0u0v.7) ([ee4d657](https://github.com/goatherdai/yaah/commit/ee4d657b20aede02323e9375997b62a1cccd6dd5))
* **workflow:** proposal linearity and settlement validation WF020-WF029 (yaah-0u0v.7) ([7e6bc5d](https://github.com/goatherdai/yaah/commit/7e6bc5deb9153b7956a111baece7e984f16891d1))
* **workflow:** replay mode and resume idempotency hardening (yaah-0u0v.25) ([#1676](https://github.com/goatherdai/yaah/issues/1676)) ([d82b290](https://github.com/goatherdai/yaah/commit/d82b290e040a4bc557285269ae0ce037ab01676e))
* **workflow:** runtime workflow execution + 'yaah workflow run' CLI (yaah-0u0v.12) ([#1644](https://github.com/goatherdai/yaah/issues/1644)) ([436a1da](https://github.com/goatherdai/yaah/commit/436a1da8816a31f669e84f4dda4856c5d4d07e33))
* **workflow:** select node with judge, first_success, and smallest_diff (yaah-0u0v.20) ([#1659](https://github.com/goatherdai/yaah/issues/1659)) ([65f5008](https://github.com/goatherdai/yaah/commit/65f500854bcd1f25f391a88e7458ac1b2972bf46))
* **workflow:** standalone workflow run + readable explain mermaid ([#1664](https://github.com/goatherdai/yaah/issues/1664)) ([b927acd](https://github.com/goatherdai/yaah/commit/b927acdace95b4ab6bb35ee93680a50789b37a45))
* **workflow:** structural validation WF001-WF005 (yaah-0u0v.5) ([d5f1740](https://github.com/goatherdai/yaah/commit/d5f174016efd6e12bd45ee9153acc43e2c23eeee))
* **workflow:** structural validation WF001-WF005 + bench IR mapping (yaah-0u0v.5, yaah-0u0v.10) ([c84021f](https://github.com/goatherdai/yaah/commit/c84021fe22effd63d305a31a82ba854374b56afc))
* **workflow:** validate and explain CLI skeleton (yaah-0u0v.9) ([a867597](https://github.com/goatherdai/yaah/commit/a867597e80d7d9538a7cba969fe3bd795ddc4405))
* **workflow:** validate and explain CLI skeleton (yaah-0u0v.9) ([fc664ce](https://github.com/goatherdai/yaah/commit/fc664ceb85fd16728256f14cd59e8bfb6a32bb92))
* **workflow:** value and template validation WF010-WF014 (yaah-0u0v.6) ([3516e01](https://github.com/goatherdai/yaah/commit/3516e0128e18129789f81a944335e555956a9b26))
* **workflow:** value/template WF010-WF014 + authority/cost WF030-WF036 validation (yaah-0u0v.6, yaah-0u0v.8) ([4891675](https://github.com/goatherdai/yaah/commit/489167513695cfeddb42769801d1b2c9e99ba3a6))
* **workflow:** workflow trace records and explain --from-trace (yaah-0u0v.17) ([#1655](https://github.com/goatherdai/yaah/issues/1655)) ([c6cece4](https://github.com/goatherdai/yaah/commit/c6cece447416bae051a3f4a9a67c0283062aac99))
* **workflow:** workflow-level on_abort dispositions (yaah-0u0v.24) ([#1672](https://github.com/goatherdai/yaah/issues/1672)) ([c1bb6ce](https://github.com/goatherdai/yaah/commit/c1bb6ce5cc30d81c08dbc1ec500d367a30577223))


### Bug Fixes

* **acpclient:** deny external ACP agent permission requests by default (yaah-mow8 PR A) ([#498](https://github.com/goatherdai/yaah/issues/498)) ([53f3c74](https://github.com/goatherdai/yaah/commit/53f3c7450d56a69153d4ac54b24d235ba9d8114b))
* **acpclient:** route external ACP agent permission requests through the session approval bridge (yaah-mow8 PR B) ([#503](https://github.com/goatherdai/yaah/issues/503)) ([64be536](https://github.com/goatherdai/yaah/commit/64be53696d9998afd3ff10943505c7436bb86f6d))
* **acp:** keep synthetic tool carriers out of resumed model context ([#391](https://github.com/goatherdai/yaah/issues/391)) ([b3873d6](https://github.com/goatherdai/yaah/commit/b3873d6efb4b4b299f87707151689dfa33ce49a9))
* **acp:** load the model picker lazily so session/new always carries it ([#378](https://github.com/goatherdai/yaah/issues/378)) ([61e140b](https://github.com/goatherdai/yaah/commit/61e140be1a33f0bf40ce402df320bdd9f92746dd))
* **acp:** use jsonrpc wire types in client_request test ([#484](https://github.com/goatherdai/yaah/issues/484)) ([a2d564b](https://github.com/goatherdai/yaah/commit/a2d564bfca07e7b5ca9f27e1d346cadaceedfc22))
* **agent:** bound degenerate model output and close sessions on exit ([#1668](https://github.com/goatherdai/yaah/issues/1668)) ([1feb57d](https://github.com/goatherdai/yaah/commit/1feb57d39ea96889c6443a94af90abc6c1d5eb11))
* **agent:** line-align truncation cuts and make single-line spills pageable ([da41197](https://github.com/goatherdai/yaah/commit/da411971da72377a4f058ec1e7e9cda5aae0b808))
* **agent:** line-align truncation cuts and make single-line spills pageable (yaah-was9.13, yaah-was9.14) ([1e7b0b0](https://github.com/goatherdai/yaah/commit/1e7b0b01e84a1e4eede3006db77092e0457c1a61))
* **agent:** preserve no-registry behavior for typed-nil ports ([54c66b4](https://github.com/goatherdai/yaah/commit/54c66b46e433b5f1ea2998cd7fcd77e6ad7101ba))
* **agent:** rename duplicate tool_use ids on arrival so tool turns can't brick a session (yaah-yfxg) ([#1648](https://github.com/goatherdai/yaah/issues/1648)) ([02970a2](https://github.com/goatherdai/yaah/commit/02970a2d25fb08180fe2061523d3f300bdcacb1b))
* **beads:** restore v1.3.1 git hooks and correct the dev-issue export comment ([#345](https://github.com/goatherdai/yaah/issues/345)) ([7e27b59](https://github.com/goatherdai/yaah/commit/7e27b59452ad6e8468cd4d300d12c49a4ab85d5b))
* **budget:** close yaah-1613 residuals — usage pin, REPL summary, span model, warning test ([#609](https://github.com/goatherdai/yaah/issues/609)) ([c9d75f3](https://github.com/goatherdai/yaah/commit/c9d75f3643b617df9a37eb63de7a5e6e15d2d729))
* close PR [#398](https://github.com/goatherdai/yaah/issues/398) review findings - atomic handoff lifecycle, cancel separation, revert safety, per-generation usage keys, failed-seal gate ([#400](https://github.com/goatherdai/yaah/issues/400)) ([2c550cd](https://github.com/goatherdai/yaah/commit/2c550cde70d46f29435cf5ab4f65fd803925d651))
* **control:** expire question/approval dialogs when the asker stops waiting; mark defaulted answers (yaah-i8a8) ([#599](https://github.com/goatherdai/yaah/issues/599)) ([28134fd](https://github.com/goatherdai/yaah/commit/28134fdaf2623ffe0eb00533ee6a41b6c5b88c5b))
* **delegate:** dispatch prompts rewrite host-absolute workspace paths to repo-relative (yaah-ypqn) ([#530](https://github.com/goatherdai/yaah/issues/530)) ([c0ee437](https://github.com/goatherdai/yaah/commit/c0ee437829fcb451d8a0f53007347eaca156bcb3))
* **dispatch:** cover container and background lanes in guard-denial reporting ([#384](https://github.com/goatherdai/yaah/issues/384)) ([6316ca0](https://github.com/goatherdai/yaah/commit/6316ca082b8cfd92e82f569b9756600422179968))
* **dispatch:** follow-up hardening for work-unit repo discovery ([#525](https://github.com/goatherdai/yaah/issues/525)) ([9a1b2f3](https://github.com/goatherdai/yaah/commit/9a1b2f3d829834d056f65412aa04c71a314447b6))
* **dispatch:** never delete an untracked parent path on settle (yaah-3gxh) ([#514](https://github.com/goatherdai/yaah/issues/514)) ([a097f44](https://github.com/goatherdai/yaah/commit/a097f44f1d5639d9e938143578fff0b295fd457b))
* **dispatch:** report supervisor guard denials in sub-agent envelopes ([#382](https://github.com/goatherdai/yaah/issues/382)) ([9b0f113](https://github.com/goatherdai/yaah/commit/9b0f11371c7cee295a3a67d25ff159b07b8f65b2))
* **dispatch:** scope base_ref settlement guidance and pin the durable spelling routes (yaah-witj) ([#430](https://github.com/goatherdai/yaah/issues/430)) ([56a528f](https://github.com/goatherdai/yaah/commit/56a528fbc640e0e32b61c3aa7f1275a7b3594169))
* **dispatch:** settlement atomicity — journal-before-write + reservation CAS (yaah-km2s) ([#653](https://github.com/goatherdai/yaah/issues/653)) ([fe2ff2f](https://github.com/goatherdai/yaah/commit/fe2ff2f8e33927997733463a60811d40ce335e48))
* **harness:** close five ergonomics bugs ([#532](https://github.com/goatherdai/yaah/issues/532)) ([6cb914f](https://github.com/goatherdai/yaah/commit/6cb914f6b60f3a20494c5833a908432277cd2b5d))
* **harness:** close three context-loss bugs ([#540](https://github.com/goatherdai/yaah/issues/540)) ([8a2ed1b](https://github.com/goatherdai/yaah/commit/8a2ed1b2735f7da757cc4f86bc4e5c700962af89))
* **harness:** close three wake-lifecycle bugs ([#548](https://github.com/goatherdai/yaah/issues/548)) ([28ed0b9](https://github.com/goatherdai/yaah/commit/28ed0b984349ddcb5f732837e06b87045bcc1ee1))
* **host:** refuse a dispatch whose isolation posture cannot be enforced ([c807b76](https://github.com/goatherdai/yaah/commit/c807b76091bc7681fb9b44fb154f2b7dfb6a3527))
* **ir:** resolve-time fidelity for settle policy, selector field, and loop index (yaah-0u0v.31, yaah-0u0v.32, yaah-0u0v.33) ([3b3a6ba](https://github.com/goatherdai/yaah/commit/3b3a6ba11870623bdf4587faa4e78e6f9651fc88))
* **ir:** resolve-time fidelity for settle policy, selector field, and loop index (yaah-0u0v.31/.32/.33) ([972617b](https://github.com/goatherdai/yaah/commit/972617b2e25adfc26ebf29c24ef2c39cf6729336))
* **jail:** refuse nested confinement trampolines (yaah-nbk1) ([#509](https://github.com/goatherdai/yaah/issues/509)) ([9d6ac82](https://github.com/goatherdai/yaah/commit/9d6ac82fd5d8026713295fb9f648539677396318))
* **janitor:** address review — safe set is terminal + worktree-shaped, read-only scan ([143b576](https://github.com/goatherdai/yaah/commit/143b576edc9075202ea0dea20030920f69aeb268))
* **janitor:** address review — TOCTOU re-verification, safe defaults, audit trail ([55519e0](https://github.com/goatherdai/yaah/commit/55519e08b56f2f59fd57040777cde89cd381d576))
* **janitor:** age test fixtures via the directory, not the .git file ([adab70d](https://github.com/goatherdai/yaah/commit/adab70dcdbe4546c9a24c75b68fb85fb8d79d0a2))
* **janitor:** decide worktree ownership by filesystem identity, not path strings ([b3a03c3](https://github.com/goatherdai/yaah/commit/b3a03c30a4322fc1b958aac7ee38a4fc21f936d1))
* **janitor:** make --force lift the age gate instead of disabling reclamation ([#332](https://github.com/goatherdai/yaah/issues/332)) ([7fb35ea](https://github.com/goatherdai/yaah/commit/7fb35eaca57d4f4861bf74d078b0d403639f8600))
* **janitor:** re-verify liveness through symlinked-platform orphan case ([c86f360](https://github.com/goatherdai/yaah/commit/c86f3604d295e060b35df04577242451daa46787))
* **jobs:** finish wake-lifecycle review follow-ups ([#552](https://github.com/goatherdai/yaah/issues/552)) ([74490fd](https://github.com/goatherdai/yaah/commit/74490fd271b148ce407e6246a5a6f7015a24499e))
* **llm:** Robin round-2 follow-ups from [#558](https://github.com/goatherdai/yaah/issues/558) (yaah-70ay.6) ([#562](https://github.com/goatherdai/yaah/issues/562)) ([3f395f2](https://github.com/goatherdai/yaah/commit/3f395f26400379411d7098d6332a457378918ce1))
* **mcp:** detect framing after leading whitespace on the stdio server (yaah-czzd) ([#486](https://github.com/goatherdai/yaah/issues/486)) ([52a53b9](https://github.com/goatherdai/yaah/commit/52a53b960488ff983f100483e954df2ac9e2a90d))
* **pipeline:** carry the loop cap's truncation verdict on ToolResult (yaah-icem) ([#517](https://github.com/goatherdai/yaah/issues/517)) ([49cf342](https://github.com/goatherdai/yaah/commit/49cf3425ebc51c3734deeaf9278d47ee0cadb864))
* **pipeline:** correct intent-loop progress classification ([#575](https://github.com/goatherdai/yaah/issues/575)) ([aa8bd9d](https://github.com/goatherdai/yaah/commit/aa8bd9d896ae7882e11f63a4b58b638e007b82fa))
* **pipeline:** intent_loop stops steering a coordinator, and progress now requires evidence (yaah-3mxp) ([#512](https://github.com/goatherdai/yaah/issues/512)) ([99f1b85](https://github.com/goatherdai/yaah/commit/99f1b854e393880b4d97dd124ec5d59f2dff8802))
* **process:** close the process manager on session teardown and kill the whole tree on POSIX (yaah-i1c1) ([#459](https://github.com/goatherdai/yaah/issues/459)) ([a577c5d](https://github.com/goatherdai/yaah/commit/a577c5d0d74734f253f54807168e5c0045c900b4))
* **providers:** attribute fallback errors to the serving provider and trim foreign history on thinking-mode swap ([#341](https://github.com/goatherdai/yaah/issues/341)) ([1f3b9b6](https://github.com/goatherdai/yaah/commit/1f3b9b6b85767eaf06d34024fa0e8ee4173ddda6))
* **providers:** list models for Anthropic-mode providers (yaah-0cks) ([#644](https://github.com/goatherdai/yaah/issues/644)) ([d5da6b1](https://github.com/goatherdai/yaah/commit/d5da6b15e2ac7f14f4c0f6f909fab21baecd57c7))
* **providers:** remove stray closing brace breaking main build (yaah-ifa9) ([#651](https://github.com/goatherdai/yaah/issues/651)) ([fbe6379](https://github.com/goatherdai/yaah/commit/fbe63799875967508e84475e145008ea70ecf590))
* **providers:** separate merged Anthropic user text (yaah-vkbu) ([#643](https://github.com/goatherdai/yaah/issues/643)) ([9d1c135](https://github.com/goatherdai/yaah/commit/9d1c135cdcb8742ca8642b5e33fb30c5a9f40dcb))
* **prune:** gate soft-prune on context pressure — stop stubbing results at 2% of the window (yaah-waxn.3) ([#506](https://github.com/goatherdai/yaah/issues/506)) ([f48684f](https://github.com/goatherdai/yaah/commit/f48684ffcd8b4f1a6cbc5d790863e15797765d7c))
* **pubsub:** cap each subscriber's share of the must-deliver budget (yaah-bjq1) ([#490](https://github.com/goatherdai/yaah/issues/490)) ([c2db200](https://github.com/goatherdai/yaah/commit/c2db2005435359025e3acc53f13f2748492bee9d))
* **resume:** dedupe tool results, harden the persist guard, and bump tviewmd/goatherd-runtime ([#376](https://github.com/goatherdai/yaah/issues/376)) ([3a12738](https://github.com/goatherdai/yaah/commit/3a12738ea76e1f3343018859d9410e90a03a7a86))
* **resume:** drop duplicate tool results and prevent re-persisting them ([#348](https://github.com/goatherdai/yaah/issues/348)) ([39ea58b](https://github.com/goatherdai/yaah/commit/39ea58b85ffab89c79756d147cf99bec198edebf))
* **review:** redact PG DSN credentials in Describe(); PR-316 review fixes ([de8874f](https://github.com/goatherdai/yaah/commit/de8874f8b15a6a0b6bdda03e31eb4f726961d32c))
* **safety:** deny gate scans verbs, not data arguments (yaah-0lx8) ([#421](https://github.com/goatherdai/yaah/issues/421)) ([3c1e29c](https://github.com/goatherdai/yaah/commit/3c1e29cd408e5d854fe7aa5ff0b5ddeb75dc31ce))
* **supervision:** cite the confinement the worktree run actually had ([#359](https://github.com/goatherdai/yaah/issues/359)) ([6cc4b5a](https://github.com/goatherdai/yaah/commit/6cc4b5a776916f7f2dd4d5cfa56c81154f249379))
* **supervision:** close the generation before the halt stop capture; pin chained-revert context lifetime ([#523](https://github.com/goatherdai/yaah/issues/523)) ([e806d10](https://github.com/goatherdai/yaah/commit/e806d102c0b955e2aeff5e125e86e7d730361afc))
* **supervision:** close the redirect claim window at sequence teardown (yaah-v7ce) ([#516](https://github.com/goatherdai/yaah/issues/516)) ([040bccb](https://github.com/goatherdai/yaah/commit/040bccb1a858c2ffc4d69a7cb107fd026254a8d5))
* **themes:** readable dim for nord and builtin light + [#591](https://github.com/goatherdai/yaah/issues/591) review follow-ups (yaah-b2sg) ([#594](https://github.com/goatherdai/yaah/issues/594)) ([58c2796](https://github.com/goatherdai/yaah/commit/58c27967f5399cd2289f997a2c07b3a3a3195e96))
* **tool-lifecycle:** a cancelled tool end is cancelled in every live view and never a trace failure (yaah-77f1.3) ([#502](https://github.com/goatherdai/yaah/issues/502)) ([b8b8c64](https://github.com/goatherdai/yaah/commit/b8b8c642ebfbecbee102573841d8fab1148b005c))
* **tools:** close the RecordingTool evidence window (yaah-1615) ([#387](https://github.com/goatherdai/yaah/issues/387)) ([9fe1f22](https://github.com/goatherdai/yaah/commit/9fe1f22e82ac2388ccc903d1d7e44b8f9864f285))
* **tools:** dedupe the glob truncation footer and clarify the empty-match count ([#344](https://github.com/goatherdai/yaah/issues/344)) ([4293a33](https://github.com/goatherdai/yaah/commit/4293a33f25401b954682d99e07689289e2b0f74c))
* **tools:** guard move/copy and bulk_files on every lane (yaah-1610) ([#385](https://github.com/goatherdai/yaah/issues/385)) ([eb79850](https://github.com/goatherdai/yaah/commit/eb79850452817060ab7826b545a740115b427916))
* **tools:** harden typed-nil service and pin role filter contract ([9ba47eb](https://github.com/goatherdai/yaah/commit/9ba47eba3f3f1e4f3dea6f2eff6ee24f64f20785))
* **tools:** kill the whole shell tree on timeout ([#567](https://github.com/goatherdai/yaah/issues/567)) ([d55a8c9](https://github.com/goatherdai/yaah/commit/d55a8c9b6d55579c06f93f8116186b7689c046a3))
* **tools:** make Belt and Registry safe for concurrent tool calls (yaah-2ke5) ([#444](https://github.com/goatherdai/yaah/issues/444)) ([afb3ea6](https://github.com/goatherdai/yaah/commit/afb3ea6436d94ce6b99f9fed1035cb84ddc42cd5))
* **tools:** make the dispatch-worktree git-write rule explicit (yaah-pvm8) ([#425](https://github.com/goatherdai/yaah/issues/425)) ([111e413](https://github.com/goatherdai/yaah/commit/111e4130b8fb6123b5229d0cbf0319492d07bf4a))
* **tools:** omit the retry hint at the timeout cap (yaah-waxn.6) ([#556](https://github.com/goatherdai/yaah/issues/556)) ([25e5a4a](https://github.com/goatherdai/yaah/commit/25e5a4ac74d2e5c9a93f0d4e7d160a68b08678c0))
* **tools:** raise the shell timeout default and name the override (yaah-waxn.6) ([#550](https://github.com/goatherdai/yaah/issues/550)) ([1228fe3](https://github.com/goatherdai/yaah/commit/1228fe36638ebee409ec39cb6c1d082fd1ee6422))
* **tools:** retry a Windows atomic replace while another handle holds the target ([#1673](https://github.com/goatherdai/yaah/issues/1673)) ([8984994](https://github.com/goatherdai/yaah/commit/898499462842b3bea44475fafb9a6e07815e6b44))
* **tools:** share context keys with the engine across the move ([4c28243](https://github.com/goatherdai/yaah/commit/4c28243945548b4aceda3d9d5cbcd8b7309fb48f))
* **tui:** attribute dropped tool updates and honour end-before-start (yaah-77f1 slice A, child 2) ([#469](https://github.com/goatherdai/yaah/issues/469)) ([d32a30a](https://github.com/goatherdai/yaah/commit/d32a30af6854cafe0e483d2dd2a38cba9ea64bbd))
* **tui:** consume the wheel and paint the pane's chrome background ([#452](https://github.com/goatherdai/yaah/issues/452)) ([86d51e4](https://github.com/goatherdai/yaah/commit/86d51e4906d842f200bbb0d36ba7470c7484d19a))
* **tui:** continue-prompt wording + honest expiry-drain docs (yaah-2qoy, yaah-ob9p) ([#606](https://github.com/goatherdai/yaah/issues/606)) ([11382f7](https://github.com/goatherdai/yaah/commit/11382f71aece0122a5003db64ab59f0ab961f95f))
* **tui:** honor YAAH_THEME environment selection (yaah-5aht) ([#641](https://github.com/goatherdai/yaah/issues/641)) ([81659d3](https://github.com/goatherdai/yaah/commit/81659d372e089be73a57ecfa1164750f242136a6))
* **tui:** let Enter accept the highlighted :command typeahead row ([#336](https://github.com/goatherdai/yaah/issues/336)) ([a12cd6f](https://github.com/goatherdai/yaah/commit/a12cd6fa06a6c497de81cb6f9835d66ff40cdcd5))
* **tui:** make the : command menu show the full palette ([#334](https://github.com/goatherdai/yaah/issues/334)) ([704e801](https://github.com/goatherdai/yaah/commit/704e801694a43ccdb958d50c5c96223399e7592b))
* **tui:** rank exact command matches first in the : typeahead ([#338](https://github.com/goatherdai/yaah/issues/338)) ([ef2e6d6](https://github.com/goatherdai/yaah/commit/ef2e6d6c4b88b6f4444f14aefec7521710fbdec3))
* **tui:** restore an empty-content error tool row as a failed block (yaah-dstx) ([#629](https://github.com/goatherdai/yaah/issues/629)) ([a0f7dc0](https://github.com/goatherdai/yaah/commit/a0f7dc0656b7937952de239c033c3b897f3e6e78))
* **tui:** self-healing sweep for stuck tool blocks ([#455](https://github.com/goatherdai/yaah/issues/455)) ([c590d99](https://github.com/goatherdai/yaah/commit/c590d9955082bb863d416901157258b620dc4541))
* **tui:** session-unique tool-call identity and state-aware settlement (yaah-77f1 slice A) ([#467](https://github.com/goatherdai/yaah/issues/467)) ([7083db5](https://github.com/goatherdai/yaah/commit/7083db53469b1fa3b7ce49db0cf97ae3eef0c7d0))
* **tui:** show the Compacting gauge for manual :compact (yaah-uite) ([#602](https://github.com/goatherdai/yaah/issues/602)) ([4869a9a](https://github.com/goatherdai/yaah/commit/4869a9a6b17ed0b31422997798e094e212d60278))
* **tui:** single honest stop line — interrupting → interrupted in place (yaah-e4j8) ([#614](https://github.com/goatherdai/yaah/issues/614)) ([7772173](https://github.com/goatherdai/yaah/commit/77721739efa3ca45e193b48547f60f70084ac4b1))
* **tui:** stop wake-started turns from the TUI (yaah-l2z1) ([#457](https://github.com/goatherdai/yaah/issues/457)) ([7e71937](https://github.com/goatherdai/yaah/commit/7e71937a57025a34944635576a1c5294789a48e2))
* **tui:** theme the prompt input content row (yaah-b2sg) ([#591](https://github.com/goatherdai/yaah/issues/591)) ([bff3305](https://github.com/goatherdai/yaah/commit/bff3305a3dd8d0eb3a5e3790cb80767a93181b4a))
* **web:** bound SSE writes and surface broker drop counts (yaah-zdzm) ([#475](https://github.com/goatherdai/yaah/issues/475)) ([5a8d2bd](https://github.com/goatherdai/yaah/commit/5a8d2bdb0c18bc34206eda5c5dbef28a65e97420))
* **workflow:** accept a seeded repair arm under WF021 (yaah-m2b6) ([#638](https://github.com/goatherdai/yaah/issues/638)) ([78ac8a2](https://github.com/goatherdai/yaah/commit/78ac8a290447e75d88de3c5f8bae280311a7c065))
* **workflow:** address review findings on the architecture-review example ([6349fd8](https://github.com/goatherdai/yaah/commit/6349fd818e14c58c3d1cdc6a368f33c9b87b2de0))
* **workflow:** an oversized prompt interpolation is a refusal, not a preview ([a1fd799](https://github.com/goatherdai/yaah/commit/a1fd79906c1801ed9aef2ee4b58d3b9f023e27de))
* **workflow:** attribute an exceeded host ceiling correctly in WF033 (review) ([5626063](https://github.com/goatherdai/yaah/commit/5626063f51384472dc0cbcadd19eea160ec25fdd))
* **workflow:** cancel the attempt abandonHead drops, killing the late-envelope abort cascade (yaah-wcem) ([#636](https://github.com/goatherdai/yaah/issues/636)) ([e61d32f](https://github.com/goatherdai/yaah/commit/e61d32f9242b11aa1cc3ae74a4a3a0a367a6b799))
* **workflow:** clean up doc comments left by the file split ([bcae8f9](https://github.com/goatherdai/yaah/commit/bcae8f98241aee76d7dee89990f97aa2a73006d1))
* **workflow:** consume a wake generation on every Completed read (yaah-uwgz) ([#633](https://github.com/goatherdai/yaah/issues/633)) ([724d159](https://github.com/goatherdai/yaah/commit/724d15981c1318658c43f1dc62d05522a0c4c872))
* **workflow:** consume stored completions before Block arms ([#494](https://github.com/goatherdai/yaah/issues/494)) ([250a087](https://github.com/goatherdai/yaah/commit/250a087136362a095bd46493a8fc3f04168c7c00))
* **workflow:** do not re-price a negative budget against the host ceiling (review) ([427507e](https://github.com/goatherdai/yaah/commit/427507e219aaa2a20c164e83ae0724e224be29fb))
* **workflow:** emit renders the full report; gate pins the report-lane gap ([0f6fd77](https://github.com/goatherdai/yaah/commit/0f6fd7770fbbc4890ee7caffdb28eba52860977b))
* **workflow:** honest settle door, real diff review, recoverable abort ([#563](https://github.com/goatherdai/yaah/issues/563)) ([6d7c61f](https://github.com/goatherdai/yaah/commit/6d7c61fa579baa0f1de3f5aa75a1ee3c89b765c2))
* **workflow:** honor the documented report contracts (review [#1640](https://github.com/goatherdai/yaah/issues/1640)) ([958c410](https://github.com/goatherdai/yaah/commit/958c41033edd69ad870135b35157fd0bac5bc704))
* **workflow:** make the artifact path test portable to Windows ([6440f02](https://github.com/goatherdai/yaah/commit/6440f0278cda4d360b9e13f475203ea76836d31f))
* **workflow:** project run-level terminal status/reason into progress (yaah-9drc) ([#587](https://github.com/goatherdai/yaah/issues/587)) ([9731842](https://github.com/goatherdai/yaah/commit/973184269916244ec86e3424d8fee68eafd574e8))
* **workflow:** read a report-lane delegate's fenced JSON payload, not the first prose object (yaah-kjjq) ([#568](https://github.com/goatherdai/yaah/issues/568)) ([3d34dde](https://github.com/goatherdai/yaah/commit/3d34ddeae47d6e51b5d3b37d614881803ea2be4c))
* **workflow:** remove doc comments stranded by the ledger extraction ([47ecbeb](https://github.com/goatherdai/yaah/commit/47ecbeb0467827a9282f61a53ae751356fdac0ae))
* **workflow:** render the architecture-review report as markdown ([9005321](https://github.com/goatherdai/yaah/commit/900532179bc7485c5410cfedca4c6667ce8d837b))
* **workflow:** review round 2 — escape mermaid, honest findings line, proof-aligned producers ([63aee9f](https://github.com/goatherdai/yaah/commit/63aee9ff2d21de3e298892ac0afea371ad6db880))
* **workflow:** scheduler review round — honest teardown, tidy log lines (yaah-0u0v.11) ([cf6ec89](https://github.com/goatherdai/yaah/commit/cf6ec8972edff6b91bbe88045056b187ea14326b))
* **workflow:** scheduler review round 2 — Cancel drops ctx, merged stop doc, status orDash (yaah-0u0v.11) ([e7abe7b](https://github.com/goatherdai/yaah/commit/e7abe7b45a9eb018d8b634536844099c3bba8653))
* **workflow:** stop discovery from walking past the project root (yaah-1558.3) ([#555](https://github.com/goatherdai/yaah/issues/555)) ([c9addef](https://github.com/goatherdai/yaah/commit/c9addefe7d36a23f62faede0fa0af388fd8f3962))
* **workflow:** the door's prompt render carries the report budget ([6ece59f](https://github.com/goatherdai/yaah/commit/6ece59fec46c6a4e1124304adb236950cc5e3330))
* **workflow:** the door's prompt render carries the report budget ([a3b41eb](https://github.com/goatherdai/yaah/commit/a3b41ebc6035d4cd88bed47342a9e3f679678705))
* **workflow:** the emit renders the full report, and the gate pins the gap ([190f52f](https://github.com/goatherdai/yaah/commit/190f52fdc1017cbc674bec13a02549e4e3bf301c))
* **workflow:** the report is a document, not a JSON carrier ([d7ec0a0](https://github.com/goatherdai/yaah/commit/d7ec0a0dffc7d00915aa4692b23d4ca523c22c25))
* **workflow:** WF004 join-all reachability semantics + review doc clarifications (yaah-0u0v.5) ([2038bf3](https://github.com/goatherdai/yaah/commit/2038bf327b4db47a291647135b8c81f219394dc7))


### Code Refactoring

* **acp,jobs:** one cancel-then-bounded-join helper (yaah-70ay.9) ([#566](https://github.com/goatherdai/yaah/issues/566)) ([14da302](https://github.com/goatherdai/yaah/commit/14da3022afa74d64ae6a8599629e11bf588d9f96))
* **acp:** unify outbound client request lifecycle ([#477](https://github.com/goatherdai/yaah/issues/477)) ([ab1c750](https://github.com/goatherdai/yaah/commit/ab1c7506679e50c02304b3c9ccf79f6dbf7d0d7b))
* **agent:** decouple the loop and pipeline from built-in tools ([e927533](https://github.com/goatherdai/yaah/commit/e927533129510fdc5015fffe3e212b9fed131c2a))
* **agent:** decouple the loop and pipeline from built-in tools ([0c178d3](https://github.com/goatherdai/yaah/commit/0c178d3647adefd79882eb7184da3676acb49439))
* **agent:** make the tool registry a consumer-side port ([2bc33b0](https://github.com/goatherdai/yaah/commit/2bc33b0b7a3a652277e40faa5e61e3e7118a4d03))
* **agent:** make the tool registry a consumer-side port ([48b51f2](https://github.com/goatherdai/yaah/commit/48b51f2fb5d1e4874b41582e90125229b78f88f4))
* drop the legacy CLI spellings and config-key fallbacks ([234466a](https://github.com/goatherdai/yaah/commit/234466a3de8f033c564d0efd73e4e0180ec0cb9a))
* **json:** one leaf owner for the bounded first-object scan (yaah-70ay.3) ([#538](https://github.com/goatherdai/yaah/issues/538)) ([784e114](https://github.com/goatherdai/yaah/commit/784e114071f2546332bc55e0dc6e36ea29d78055))
* **llm:** one response finalization policy (yaah-70ay.6) ([#558](https://github.com/goatherdai/yaah/issues/558)) ([eb11b22](https://github.com/goatherdai/yaah/commit/eb11b22710a1226ed982653127a6b8a1777ef189))
* **mcp,acp:** extract shared internal/jsonrpc wire layer (yaah-71yi) ([#476](https://github.com/goatherdai/yaah/issues/476)) ([a7fb02a](https://github.com/goatherdai/yaah/commit/a7fb02a57063dcf4580b5cf357da2d4750833d6f))
* **pipeline:** one stripCalls owner for synthesized tool failures ([#488](https://github.com/goatherdai/yaah/issues/488)) ([075acff](https://github.com/goatherdai/yaah/commit/075acff1e5c10d0b953156531063217e52970e43))
* **providers:** one Anthropic finish-reason and usage translation (yaah-70ay.4) ([#544](https://github.com/goatherdai/yaah/issues/544)) ([cbef430](https://github.com/goatherdai/yaah/commit/cbef430cd2e54b65a97fb3a0a204afe0b5fcf647))
* rename shepherd to goatherd across yaah ([56c4393](https://github.com/goatherdai/yaah/commit/56c4393035229b99466135b8ffb66f334a5364e4))
* rename shepherd to goatherd across yaah ([e85c6eb](https://github.com/goatherdai/yaah/commit/e85c6eb126130919d0892e033b99ab1eff5ba5c1))
* **runner:** split task_runner.go god file into concern-named files (yaah-914.2) ([#637](https://github.com/goatherdai/yaah/issues/637)) ([8682ced](https://github.com/goatherdai/yaah/commit/8682ced8f66704ec1385f855d583b2dc7f9f9c00))
* **textclip:** retire local UTF-8 cut loops ([#479](https://github.com/goatherdai/yaah/issues/479)) ([11ad722](https://github.com/goatherdai/yaah/commit/11ad722ddf778ec7c489da88ab3dfc792f39d801))
* **toolcontract:** one mutating-action classifier (yaah-70ay.15) ([#572](https://github.com/goatherdai/yaah/issues/572)) ([42e01be](https://github.com/goatherdai/yaah/commit/42e01be983002b273f14dac57bf4d756a0f62345))
* **tools:** break the reverse import into the agent family ([e06b848](https://github.com/goatherdai/yaah/commit/e06b84820766ad4ccd5ab76c39101055c2b4e7a9))
* **tools:** break the reverse import into the agent family ([621283f](https://github.com/goatherdai/yaah/commit/621283fc983b32ac89fa1cb5a3a5a7995e7399e4))
* **tui:** differential transcript painter (yaah-1bxl T3) ([#446](https://github.com/goatherdai/yaah/issues/446)) ([a39ed45](https://github.com/goatherdai/yaah/commit/a39ed4541327839eeb55236a3d04428f7970ca35))
* **tui:** replace tool-loss state with one per-turn ledger (yaah-ol3r) ([#471](https://github.com/goatherdai/yaah/issues/471)) ([2d04396](https://github.com/goatherdai/yaah/commit/2d043968627c6f7720dd6096907e3befe6dcff00))
* **types:** one Usage.Accumulate fold for all token aggregation (yaah-70ay.5) ([#549](https://github.com/goatherdai/yaah/issues/549)) ([fb4d421](https://github.com/goatherdai/yaah/commit/fb4d42118ad52e778cb04a1a2665fd048660e3ec))
* **workflow:** alias resolved enums to their authoring types ([b7b51c2](https://github.com/goatherdai/yaah/commit/b7b51c2f9dab36429facb047d69fc6f929c8c1d1))
* **workflow:** alias resolved enums to their authoring types ([235aa17](https://github.com/goatherdai/yaah/commit/235aa17c5c9416597a213140d75a451283e4765d))
* **workflow:** assert node payload matches its kind at resolve time ([68e5233](https://github.com/goatherdai/yaah/commit/68e52330f5759ecf225dd212405f6dde62ac1736))
* **workflow:** assert node payload matches its kind at resolve time ([f65cbbc](https://github.com/goatherdai/yaah/commit/f65cbbcc4ecf630b2cf1bdad20ae2451fc4f9cda))
* **workflow:** extract Run proposal and instance ledgers ([4973a0e](https://github.com/goatherdai/yaah/commit/4973a0e79e04e1fc2f8cbb1da3be743ccc0ba422))
* **workflow:** extract Run proposal and instance ledgers ([db1aaf1](https://github.com/goatherdai/yaah/commit/db1aaf1d96b5056651f6e95bf4aff8d3658a2c7f))
* **workflow:** extract trace, join, and ready sub-ledgers from Run ([#370](https://github.com/goatherdai/yaah/issues/370)) ([87c2673](https://github.com/goatherdai/yaah/commit/87c2673351e2d9cc312d82a96029d77f0b7e9728))
* **workflow:** record call child outcome as structured fields ([1c565bc](https://github.com/goatherdai/yaah/commit/1c565bcc0a864f84d9b6b9a92bb35fc22db1b721))
* **workflow:** record call child outcome as structured fields ([25ae70d](https://github.com/goatherdai/yaah/commit/25ae70d70a8759ffa6c5da80e8c67376eebc94d3))
* **workflow:** share the intrinsic validation family chain ([c4e17b0](https://github.com/goatherdai/yaah/commit/c4e17b03d5dcc3634b802a905603bcf1b1ac28ff))
* **workflow:** split the two largest files and tidy artifact paths ([b12868a](https://github.com/goatherdai/yaah/commit/b12868a11692c37f4d31cc3b19a0a6c5f37c8afc))
* **workflow:** split the two largest files and tidy artifact paths ([e56baa3](https://github.com/goatherdai/yaah/commit/e56baa38e9739c2fe3ac33f0c82c76f8a15bceae))


### Documentation

* **agents:** keep thread resolution with the reviewer on rejections ([#442](https://github.com/goatherdai/yaah/issues/442)) ([442560b](https://github.com/goatherdai/yaah/commit/442560b3219c99f5a39760f7bb51cb4c57fa66ed))
* **agents:** record the review-fix protocol ([#440](https://github.com/goatherdai/yaah/issues/440)) ([789a524](https://github.com/goatherdai/yaah/commit/789a524853d8291b64becdd30ee14cffc6ac8207))
* brag the workflow DSL, add parity audits and a bead-to-PR workflow spec ([#380](https://github.com/goatherdai/yaah/issues/380)) ([7086d73](https://github.com/goatherdai/yaah/commit/7086d734fe2704f8eb94d3d605d476f2cba9bd10))
* **dispatch:** steer sub-agents to targeted tests, parent runs full gates ([#394](https://github.com/goatherdai/yaah/issues/394)) ([bb65b66](https://github.com/goatherdai/yaah/commit/bb65b663d63696cc56a7121ab81fcdddb67096a6))
* **ir:** pin the no-op selector field semantics as a retention filter (review) ([f4ca04d](https://github.com/goatherdai/yaah/commit/f4ca04df4a8de60554327ca0d1dc400484bfa9af))
* **parity:** complete the Shepherd↔yaah supervision parity epic ([#365](https://github.com/goatherdai/yaah/issues/365)) ([b8eb472](https://github.com/goatherdai/yaah/commit/b8eb47256be25a18f2f1f683382e8a60b765c6c4))
* reconcile documentation drift and brag supervised agents ([#553](https://github.com/goatherdai/yaah/issues/553)) ([f0e532c](https://github.com/goatherdai/yaah/commit/f0e532c2f05dc2107ea30f8e1ef7855db6c26942))
* workflow subsystem architecture audit ([c3fc397](https://github.com/goatherdai/yaah/commit/c3fc39742b86a8ee118d013735dd2794f60012ad))
* workflow subsystem architecture audit ([3a3edeb](https://github.com/goatherdai/yaah/commit/3a3edeb4713ed7320d6b78f12f02deeb3c0f5402))
* **workflow:** bench IR mapping and bounded-repair golden (yaah-0u0v.10) ([0fb3beb](https://github.com/goatherdai/yaah/commit/0fb3beb297ba61e44dfb030eb687d0dee3bf24ae))
* **workflow:** five bench tasks and docs/workflows.md (yaah-0u0v.27) ([#1681](https://github.com/goatherdai/yaah/issues/1681)) ([4977634](https://github.com/goatherdai/yaah/commit/497763488d460eab28c72acfd4dbf1d927500457))
* **workflow:** track the workflow DSL design plan in-repo ([#1662](https://github.com/goatherdai/yaah/issues/1662)) ([0a799a0](https://github.com/goatherdai/yaah/commit/0a799a0c18854526f35c447fff3ac6551f4afe4b))


### CI / Build

* **review:** pin Robin action to v2.13.5 via direct action step ([#435](https://github.com/goatherdai/yaah/issues/435)) ([66bae40](https://github.com/goatherdai/yaah/commit/66bae409f7b95fe18f41855f4a3775b4d15a340c))


### Tests

* address PG e2e review — rerun-safe ids, real deferred path, reclaim proof ([49b00c7](https://github.com/goatherdai/yaah/commit/49b00c7d913061daa36718efad78299da06c8c39))
* **agent:** make the outcome fixture outlast the coarsest CI clock (yaah-9pch) ([#481](https://github.com/goatherdai/yaah/issues/481)) ([2b8a8af](https://github.com/goatherdai/yaah/commit/2b8a8af31b9d8f7ce5097fa1aade26e76e170951))
* **cmd:** architecture-review example drives a restricted end-to-end run ([e09fdb9](https://github.com/goatherdai/yaah/commit/e09fdb914d2fb977d207a7d278b37f8b44615be0))
* **cmd:** architecture-review example end-to-end restriction run ([c32f81e](https://github.com/goatherdai/yaah/commit/c32f81e5b6b3399306b353aab0ec356792a22961))
* **cmd:** pin the example's unenforced report-lane posture by name ([5b2fc51](https://github.com/goatherdai/yaah/commit/5b2fc510ecb27e3b811a9ecd21e025bfb413d8e6))
* PG end-to-end leg for the retention delete flow ([b19ab56](https://github.com/goatherdai/yaah/commit/b19ab56188341e18ce00e09326d71cec31d62a1a))
* PG end-to-end leg for the retention delete flow ([5a27f73](https://github.com/goatherdai/yaah/commit/5a27f73e238a70d5c30280349dd3994cc1ef1557))
* **runner:** pin that resolveSubAgentConfinement attaches the scratch env (yaah-90zc) ([#531](https://github.com/goatherdai/yaah/issues/531)) ([f1f9b0c](https://github.com/goatherdai/yaah/commit/f1f9b0c85776a12e180ccc976053e13e828c5b8b))
* **tools:** corrected confined go_test/staticcheck probe for the dispatch lane (yaah-1006) ([#528](https://github.com/goatherdai/yaah/issues/528)) ([ae308ad](https://github.com/goatherdai/yaah/commit/ae308addb2f23ed3decf1c1ff177e4bd2f31a9e9))
* **tools:** match the at-cap timeout message with its unit (yaah-waxn.6) ([#560](https://github.com/goatherdai/yaah/issues/560)) ([81b7098](https://github.com/goatherdai/yaah/commit/81b7098b07ee34466579473fa91035a1a3b1ab7a))
* **tools:** share the linked-worktree fixture and boundary denial across the confinement probes (yaah-aujs) ([#536](https://github.com/goatherdai/yaah/issues/536)) ([c6ce8dc](https://github.com/goatherdai/yaah/commit/c6ce8dc3f4e081c8757fee015e0b403e51c7c486))
* **tui:** add the session-scale render gate (yaah-30t6 T0) ([#432](https://github.com/goatherdai/yaah/issues/432)) ([ce01cf1](https://github.com/goatherdai/yaah/commit/ce01cf12156102d8fa7db22bebf08e5a4e7a0a61))
* **tui:** fix pre-existing test-harness data races under -race (yaah-aamw) ([#610](https://github.com/goatherdai/yaah/issues/610)) ([04d76b5](https://github.com/goatherdai/yaah/commit/04d76b5c207483907da3914baa5cf1fcffcd0849))
* **tui:** pin caller-resolved modal colours at the assembly level (yaah-o4ff) ([#586](https://github.com/goatherdai/yaah/issues/586)) ([ca3de86](https://github.com/goatherdai/yaah/commit/ca3de867e280503357444fb111e2287795c7d0b4))
* **workflow:** close the two enum-parity drift gaps from review ([0c43622](https://github.com/goatherdai/yaah/commit/0c43622dd3bb3be9b68e0c55247b7e9b2cbcb0ec))
* **workflow:** cover the store adapter and trace vocabulary ([266594d](https://github.com/goatherdai/yaah/commit/266594dadc3932b6d0c0cbcace6e3a53ed40e20d))
* **workflow:** guard spec/ir enum drift with registry parity tests ([666635d](https://github.com/goatherdai/yaah/commit/666635d054f7314ee9f9265b9ad8e8990374ef3c))
* **workflow:** guard spec/ir enum drift with registry parity tests ([a9a2d40](https://github.com/goatherdai/yaah/commit/a9a2d40ce7646a5e83430970933ec1b2abf1c3fb))
* **workflow:** harden checkpoint persistence and share validation seam ([cf97fe2](https://github.com/goatherdai/yaah/commit/cf97fe2bfa9fa5bee4b6980c0ff63e81410bd1f7))
* **workflow:** pin the two-finding WF033 host-ceiling attribution shape ([1f8b6fa](https://github.com/goatherdai/yaah/commit/1f8b6fa277682b1bbfeda154439712d419a2e495))

## [0.260.1](https://github.com/goatherdai/yaah/compare/v0.260.0...v0.260.1) (2026-12-04)


### Bug Fixes

* **providers:** remove stray closing brace breaking main build (yaah-ifa9) ([#651](https://github.com/goatherdai/yaah/issues/651)) ([fbe6379](https://github.com/goatherdai/yaah/commit/fbe63799875967508e84475e145008ea70ecf590))

## [0.260.0](https://github.com/goatherdai/yaah/compare/v0.259.0...v0.260.0) (2026-12-04)


### Features

* **dispatch:** report-lane timeout recovery — deadline partials, 1800s cap, continue_from (yaah-szyp) ([#648](https://github.com/goatherdai/yaah/issues/648)) ([04505e0](https://github.com/goatherdai/yaah/commit/04505e0c15e3cba7708b6dc215875e9528ae6e95))

## [0.259.0](https://github.com/goatherdai/yaah/compare/v0.258.1...v0.259.0) (2026-12-04)


### Features

* **workflow:** emit OTel spans and active-run metric (yaah-1558.2) ([#645](https://github.com/goatherdai/yaah/issues/645)) ([4b2c776](https://github.com/goatherdai/yaah/commit/4b2c7769aaa5f53d43c37e06a958358a3f7ba9e9))

## [0.258.1](https://github.com/goatherdai/yaah/compare/v0.258.0...v0.258.1) (2026-12-04)


### Bug Fixes

* **providers:** separate merged Anthropic user text (yaah-vkbu) ([#643](https://github.com/goatherdai/yaah/issues/643)) ([9d1c135](https://github.com/goatherdai/yaah/commit/9d1c135cdcb8742ca8642b5e33fb30c5a9f40dcb))

## [0.258.0](https://github.com/goatherdai/yaah/compare/v0.257.1...v0.258.0) (2026-12-03)


### Features

* **workflow:** add review-fail repair to pr-from-bead (yaah-lsis) ([#640](https://github.com/goatherdai/yaah/issues/640)) ([0ccd7f4](https://github.com/goatherdai/yaah/commit/0ccd7f4c6251ac7a8149dd4b18c30945e335a68a))


### Bug Fixes

* **tui:** honor YAAH_THEME environment selection (yaah-5aht) ([#641](https://github.com/goatherdai/yaah/issues/641)) ([81659d3](https://github.com/goatherdai/yaah/commit/81659d372e089be73a57ecfa1164750f242136a6))

## [0.257.1](https://github.com/goatherdai/yaah/compare/v0.257.0...v0.257.1) (2026-12-02)


### Bug Fixes

* **workflow:** accept a seeded repair arm under WF021 (yaah-m2b6) ([#638](https://github.com/goatherdai/yaah/issues/638)) ([78ac8a2](https://github.com/goatherdai/yaah/commit/78ac8a290447e75d88de3c5f8bae280311a7c065))


### Code Refactoring

* **runner:** split task_runner.go god file into concern-named files (yaah-914.2) ([#637](https://github.com/goatherdai/yaah/issues/637)) ([8682ced](https://github.com/goatherdai/yaah/commit/8682ced8f66704ec1385f855d583b2dc7f9f9c00))

## [0.257.0](https://github.com/goatherdai/yaah/compare/v0.256.0...v0.257.0) (2026-12-02)


### Features

* **tui:** drop zoom rung 4 — ladder is 0-3 (yaah-fhot) ([#635](https://github.com/goatherdai/yaah/issues/635)) ([11adb3a](https://github.com/goatherdai/yaah/commit/11adb3a0f29c7c5cb72bad66107a12e0e555d276))
* **tui:** reasoning as a tool-like block + info-pane zoom indicator (yaah-u8pf, yaah-p4p5) ([#632](https://github.com/goatherdai/yaah/issues/632)) ([37bda93](https://github.com/goatherdai/yaah/commit/37bda933b8319fe4a59d061315da36de5d0e5188))


### Bug Fixes

* **workflow:** cancel the attempt abandonHead drops, killing the late-envelope abort cascade (yaah-wcem) ([#636](https://github.com/goatherdai/yaah/issues/636)) ([e61d32f](https://github.com/goatherdai/yaah/commit/e61d32f9242b11aa1cc3ae74a4a3a0a367a6b799))
* **workflow:** consume a wake generation on every Completed read (yaah-uwgz) ([#633](https://github.com/goatherdai/yaah/issues/633)) ([724d159](https://github.com/goatherdai/yaah/commit/724d15981c1318658c43f1dc62d05522a0c4c872))

## [0.256.0](https://github.com/goatherdai/yaah/compare/v0.255.0...v0.256.0) (2026-12-02)


### Features

* **tui:** zoom level 4 full tool results via structured spool seam — Stage D1 of yaah-74ff ([#625](https://github.com/goatherdai/yaah/issues/625)) ([f403a05](https://github.com/goatherdai/yaah/commit/f403a05f7553f1a32debcf252ca672a6f052fbdc))

## [0.255.0](https://github.com/goatherdai/yaah/compare/v0.254.0...v0.255.0) (2026-12-02)


### Features

* **tui:** remove the misshapen box-drawing border from expanded tool output ([#626](https://github.com/goatherdai/yaah/issues/626)) ([2ce5aec](https://github.com/goatherdai/yaah/commit/2ce5aec1f7b4767ffe142a64f1831eb86e469756))


### Bug Fixes

* **tui:** restore an empty-content error tool row as a failed block (yaah-dstx) ([#629](https://github.com/goatherdai/yaah/issues/629)) ([a0f7dc0](https://github.com/goatherdai/yaah/commit/a0f7dc0656b7937952de239c033c3b897f3e6e78))

## [0.254.0](https://github.com/goatherdai/yaah/compare/v0.253.0...v0.254.0) (2026-12-02)


### Features

* **todo:** session-scoped todo persistence with publish-on-attach and run-end reconciliation (yaah-dax8) ([#624](https://github.com/goatherdai/yaah/issues/624)) ([311d16b](https://github.com/goatherdai/yaah/commit/311d16b3c90ad2961396ff00856897bc6cb21c32))

## [0.253.0](https://github.com/goatherdai/yaah/compare/v0.252.0...v0.253.0) (2026-12-02)


### Features

* **tui:** persist ui.zoom across sessions — Stage B of yaah-74ff ([#622](https://github.com/goatherdai/yaah/issues/622)) ([403440b](https://github.com/goatherdai/yaah/commit/403440b1e05463ed3f7d5d6a05e25d0dc6a40d2d))

## [0.252.0](https://github.com/goatherdai/yaah/compare/v0.251.0...v0.252.0) (2026-12-02)


### Features

* **tui:** live reasoning blocks from ThinkingEvent — Stage C (yaah-ztz5) ([#621](https://github.com/goatherdai/yaah/issues/621)) ([6acdc89](https://github.com/goatherdai/yaah/commit/6acdc898169d9d16ae0febd1074f0cd04977ecfc))
* **tui:** one-line delegate markers in the conversation (yaah-3j3r) ([#620](https://github.com/goatherdai/yaah/issues/620)) ([db4e09e](https://github.com/goatherdai/yaah/commit/db4e09edae7d861e1ce8ad4dd1dff3e0c873c895))
* **tui:** transcript zoom ladder — :zoom + Ctrl+E/Y, levels 0-4 (yaah-k4y9) ([#617](https://github.com/goatherdai/yaah/issues/617)) ([bfe0590](https://github.com/goatherdai/yaah/commit/bfe059041f1a40271a8709cef361537fcc4aa968))

## [0.251.0](https://github.com/goatherdai/yaah/compare/v0.250.1...v0.251.0) (2026-12-01)


### Features

* **tui:** fold version, embedding, and cwd into a 'yaah' info pane section (yaah-dqeu) ([#615](https://github.com/goatherdai/yaah/issues/615)) ([3fd1f05](https://github.com/goatherdai/yaah/commit/3fd1f05537c7afbe5dfabb29d0d0a3653391c1a7))

## [0.250.1](https://github.com/goatherdai/yaah/compare/v0.250.0...v0.250.1) (2026-12-01)


### Bug Fixes

* **tui:** single honest stop line — interrupting → interrupted in place (yaah-e4j8) ([#614](https://github.com/goatherdai/yaah/issues/614)) ([7772173](https://github.com/goatherdai/yaah/commit/77721739efa3ca45e193b48547f60f70084ac4b1))

## [0.250.0](https://github.com/goatherdai/yaah/compare/v0.249.2...v0.250.0) (2026-12-01)


### Features

* **tui:** themeable MCP tool label and tool detail colours (yaah-1616.8) ([#612](https://github.com/goatherdai/yaah/issues/612)) ([b9178ad](https://github.com/goatherdai/yaah/commit/b9178adbeec7d4fb11ca42de5d1203988e10c7d6))


### Tests

* **tui:** fix pre-existing test-harness data races under -race (yaah-aamw) ([#610](https://github.com/goatherdai/yaah/issues/610)) ([04d76b5](https://github.com/goatherdai/yaah/commit/04d76b5c207483907da3914baa5cf1fcffcd0849))

## [0.249.2](https://github.com/goatherdai/yaah/compare/v0.249.1...v0.249.2) (2026-12-01)


### Bug Fixes

* **budget:** close yaah-1613 residuals — usage pin, REPL summary, span model, warning test ([#609](https://github.com/goatherdai/yaah/issues/609)) ([c9d75f3](https://github.com/goatherdai/yaah/commit/c9d75f3643b617df9a37eb63de7a5e6e15d2d729))

## [0.249.1](https://github.com/goatherdai/yaah/compare/v0.249.0...v0.249.1) (2026-12-01)


### Bug Fixes

* **tui:** continue-prompt wording + honest expiry-drain docs (yaah-2qoy, yaah-ob9p) ([#606](https://github.com/goatherdai/yaah/issues/606)) ([11382f7](https://github.com/goatherdai/yaah/commit/11382f71aece0122a5003db64ab59f0ab961f95f))

## [0.249.0](https://github.com/goatherdai/yaah/compare/v0.248.0...v0.249.0) (2026-12-01)


### Features

* **control:** expire the continue prompt when the asker stops waiting (yaah-3p8y) ([#603](https://github.com/goatherdai/yaah/issues/603)) ([835f531](https://github.com/goatherdai/yaah/commit/835f5315383cb708a90925f1f6b97800014b79d2))
* **memory:** archive compaction-dropped rows for resume scrollback parity (yaah-mxly) ([#604](https://github.com/goatherdai/yaah/issues/604)) ([ba61a7e](https://github.com/goatherdai/yaah/commit/ba61a7eeb069feca60f13e87c6ac2d2c3ec8a6ae))

## [0.248.0](https://github.com/goatherdai/yaah/compare/v0.247.0...v0.248.0) (2026-12-01)


### Features

* **themes:** port Synthwave 84; rename eighties to default (yaah-b2sg) ([#597](https://github.com/goatherdai/yaah/issues/597)) ([0aee77e](https://github.com/goatherdai/yaah/commit/0aee77e57536543fce2af6e601c42cdd91b5fae3))


### Bug Fixes

* **control:** expire question/approval dialogs when the asker stops waiting; mark defaulted answers (yaah-i8a8) ([#599](https://github.com/goatherdai/yaah/issues/599)) ([28134fd](https://github.com/goatherdai/yaah/commit/28134fdaf2623ffe0eb00533ee6a41b6c5b88c5b))
* **tui:** show the Compacting gauge for manual :compact (yaah-uite) ([#602](https://github.com/goatherdai/yaah/issues/602)) ([4869a9a](https://github.com/goatherdai/yaah/commit/4869a9a6b17ed0b31422997798e094e212d60278))

## [0.247.0](https://github.com/goatherdai/yaah/compare/v0.246.1...v0.247.0) (2026-12-01)


### Features

* **tui:** compaction keeps scrollback and renders the summary card (yaah-i19k) ([#596](https://github.com/goatherdai/yaah/issues/596)) ([d88d819](https://github.com/goatherdai/yaah/commit/d88d8190802743d7e801081e43f597587fcd97e0))

## [0.246.1](https://github.com/goatherdai/yaah/compare/v0.246.0...v0.246.1) (2026-12-01)


### Bug Fixes

* **themes:** readable dim for nord and builtin light + [#591](https://github.com/goatherdai/yaah/issues/591) review follow-ups (yaah-b2sg) ([#594](https://github.com/goatherdai/yaah/issues/594)) ([58c2796](https://github.com/goatherdai/yaah/commit/58c27967f5399cd2289f997a2c07b3a3a3195e96))

## [0.246.0](https://github.com/goatherdai/yaah/compare/v0.245.0...v0.246.0) (2026-11-30)


### Features

* **coop:** worker-to-worker relay for the CooperBench coop arm (yaah-cny5) ([#589](https://github.com/goatherdai/yaah/issues/589)) ([df311c6](https://github.com/goatherdai/yaah/commit/df311c6045408068cd2468f7b99e8fd6f8df864a))

## [0.245.0](https://github.com/goatherdai/yaah/compare/v0.244.1...v0.245.0) (2026-11-30)


### Features

* **workflow:** harness-friction trio — default artifact root, background workflow_run, door-side seed_from (yaah-f1ml, yaah-w0bd, yaah-lsis) ([#590](https://github.com/goatherdai/yaah/issues/590)) ([68ee42e](https://github.com/goatherdai/yaah/commit/68ee42e6aa1a140ff6118b6c066f4d6320d22d5f))

## [0.244.1](https://github.com/goatherdai/yaah/compare/v0.244.0...v0.244.1) (2026-11-30)


### Bug Fixes

* **workflow:** project run-level terminal status/reason into progress (yaah-9drc) ([#587](https://github.com/goatherdai/yaah/issues/587)) ([9731842](https://github.com/goatherdai/yaah/commit/973184269916244ec86e3424d8fee68eafd574e8))


### Tests

* **tui:** pin caller-resolved modal colours at the assembly level (yaah-o4ff) ([#586](https://github.com/goatherdai/yaah/issues/586)) ([ca3de86](https://github.com/goatherdai/yaah/commit/ca3de867e280503357444fb111e2287795c7d0b4))

## [0.244.0](https://github.com/goatherdai/yaah/compare/v0.243.0...v0.244.0) (2026-11-30)


### Features

* **tui:** theme-derived default foregrounds — light surfaces render readable (yaah-mug9) ([#584](https://github.com/goatherdai/yaah/issues/584)) ([2028d89](https://github.com/goatherdai/yaah/commit/2028d8908a035b2231ed6f0945b78d77df5f0fed))

## [0.243.0](https://github.com/goatherdai/yaah/compare/v0.242.0...v0.243.0) (2026-11-30)


### Features

* **themes:** port Dracula, Catppuccin Mocha/Latte, Nord, Gruvbox Dark ([#582](https://github.com/goatherdai/yaah/issues/582)) ([e36fd83](https://github.com/goatherdai/yaah/commit/e36fd837b24b92b899f7ad37943731aba7d1d177))

## [0.242.0](https://github.com/goatherdai/yaah/compare/v0.241.1...v0.242.0) (2026-11-30)


### Features

* **themes:** ship bundled themes/ folder with tokyo-night (yaah-jq51) ([#580](https://github.com/goatherdai/yaah/issues/580)) ([aeb6910](https://github.com/goatherdai/yaah/commit/aeb69101c810f9b9de34911ca061935cabba95b1))

## [0.241.1](https://github.com/goatherdai/yaah/compare/v0.241.0...v0.241.1) (2026-11-30)


### Bug Fixes

* **pipeline:** correct intent-loop progress classification ([#575](https://github.com/goatherdai/yaah/issues/575)) ([aa8bd9d](https://github.com/goatherdai/yaah/commit/aa8bd9d896ae7882e11f63a4b58b638e007b82fa))

## [0.241.0](https://github.com/goatherdai/yaah/compare/v0.240.1...v0.241.0) (2026-11-30)


### Features

* **tui:** workflow runs render as a single tool line + dedicated Workflow pane (yaah-aez5) ([#577](https://github.com/goatherdai/yaah/issues/577)) ([d8739ad](https://github.com/goatherdai/yaah/commit/d8739ad0c323d6f8154006042ed068e923c82206))

## [0.240.1](https://github.com/goatherdai/yaah/compare/v0.240.0...v0.240.1) (2026-11-30)


### Code Refactoring

* **toolcontract:** one mutating-action classifier (yaah-70ay.15) ([#572](https://github.com/goatherdai/yaah/issues/572)) ([42e01be](https://github.com/goatherdai/yaah/commit/42e01be983002b273f14dac57bf4d756a0f62345))

## [0.240.0](https://github.com/goatherdai/yaah/compare/v0.239.10...v0.240.0) (2026-11-30)


### Features

* **tui:** ~/.yaah/themes YAML loader with full colour surface (yaah-tjjk) ([#569](https://github.com/goatherdai/yaah/issues/569)) ([529c265](https://github.com/goatherdai/yaah/commit/529c265ee9816259631ce952bc577d1646f21c29))

## [0.239.10](https://github.com/goatherdai/yaah/compare/v0.239.9...v0.239.10) (2026-11-30)


### Bug Fixes

* **workflow:** read a report-lane delegate's fenced JSON payload, not the first prose object (yaah-kjjq) ([#568](https://github.com/goatherdai/yaah/issues/568)) ([3d34dde](https://github.com/goatherdai/yaah/commit/3d34ddeae47d6e51b5d3b37d614881803ea2be4c))

## [0.239.9](https://github.com/goatherdai/yaah/compare/v0.239.8...v0.239.9) (2026-11-30)


### Code Refactoring

* **acp,jobs:** one cancel-then-bounded-join helper (yaah-70ay.9) ([#566](https://github.com/goatherdai/yaah/issues/566)) ([14da302](https://github.com/goatherdai/yaah/commit/14da3022afa74d64ae6a8599629e11bf588d9f96))

## [0.239.8](https://github.com/goatherdai/yaah/compare/v0.239.7...v0.239.8) (2026-11-30)


### Bug Fixes

* **tools:** kill the whole shell tree on timeout ([#567](https://github.com/goatherdai/yaah/issues/567)) ([d55a8c9](https://github.com/goatherdai/yaah/commit/d55a8c9b6d55579c06f93f8116186b7689c046a3))

## [0.239.7](https://github.com/goatherdai/yaah/compare/v0.239.6...v0.239.7) (2026-11-30)


### Bug Fixes

* **workflow:** honest settle door, real diff review, recoverable abort ([#563](https://github.com/goatherdai/yaah/issues/563)) ([6d7c61f](https://github.com/goatherdai/yaah/commit/6d7c61fa579baa0f1de3f5aa75a1ee3c89b765c2))

## [0.239.6](https://github.com/goatherdai/yaah/compare/v0.239.5...v0.239.6) (2026-11-30)


### Bug Fixes

* **llm:** Robin round-2 follow-ups from [#558](https://github.com/goatherdai/yaah/issues/558) (yaah-70ay.6) ([#562](https://github.com/goatherdai/yaah/issues/562)) ([3f395f2](https://github.com/goatherdai/yaah/commit/3f395f26400379411d7098d6332a457378918ce1))

## [0.239.5](https://github.com/goatherdai/yaah/compare/v0.239.4...v0.239.5) (2026-11-30)


### Code Refactoring

* **llm:** one response finalization policy (yaah-70ay.6) ([#558](https://github.com/goatherdai/yaah/issues/558)) ([eb11b22](https://github.com/goatherdai/yaah/commit/eb11b22710a1226ed982653127a6b8a1777ef189))


### Tests

* **tools:** match the at-cap timeout message with its unit (yaah-waxn.6) ([#560](https://github.com/goatherdai/yaah/issues/560)) ([81b7098](https://github.com/goatherdai/yaah/commit/81b7098b07ee34466579473fa91035a1a3b1ab7a))

## [0.239.4](https://github.com/goatherdai/yaah/compare/v0.239.3...v0.239.4) (2026-11-30)


### Bug Fixes

* **jobs:** finish wake-lifecycle review follow-ups ([#552](https://github.com/goatherdai/yaah/issues/552)) ([74490fd](https://github.com/goatherdai/yaah/commit/74490fd271b148ce407e6246a5a6f7015a24499e))


### Documentation

* reconcile documentation drift and brag supervised agents ([#553](https://github.com/goatherdai/yaah/issues/553)) ([f0e532c](https://github.com/goatherdai/yaah/commit/f0e532c2f05dc2107ea30f8e1ef7855db6c26942))

## [0.239.3](https://github.com/goatherdai/yaah/compare/v0.239.2...v0.239.3) (2026-11-30)


### Bug Fixes

* **workflow:** stop discovery from walking past the project root (yaah-1558.3) ([#555](https://github.com/goatherdai/yaah/issues/555)) ([c9addef](https://github.com/goatherdai/yaah/commit/c9addefe7d36a23f62faede0fa0af388fd8f3962))


### Code Refactoring

* **types:** one Usage.Accumulate fold for all token aggregation (yaah-70ay.5) ([#549](https://github.com/goatherdai/yaah/issues/549)) ([fb4d421](https://github.com/goatherdai/yaah/commit/fb4d42118ad52e778cb04a1a2665fd048660e3ec))

## [0.239.2](https://github.com/goatherdai/yaah/compare/v0.239.1...v0.239.2) (2026-11-30)


### Bug Fixes

* **tools:** raise the shell timeout default and name the override (yaah-waxn.6) ([#550](https://github.com/goatherdai/yaah/issues/550)) ([1228fe3](https://github.com/goatherdai/yaah/commit/1228fe36638ebee409ec39cb6c1d082fd1ee6422))

## [0.239.1](https://github.com/goatherdai/yaah/compare/v0.239.0...v0.239.1) (2026-11-29)


### Bug Fixes

* **harness:** close three wake-lifecycle bugs ([#548](https://github.com/goatherdai/yaah/issues/548)) ([28ed0b9](https://github.com/goatherdai/yaah/commit/28ed0b984349ddcb5f732837e06b87045bcc1ee1))

## [0.239.0](https://github.com/goatherdai/yaah/compare/v0.238.2...v0.239.0) (2026-11-29)


### Features

* **tui:** theme-driven conversation/surround backgrounds — black conversation, grey surround ([#545](https://github.com/goatherdai/yaah/issues/545)) ([e8abbff](https://github.com/goatherdai/yaah/commit/e8abbff2b0f5ce56b51010685ff715de35041f03))

## [0.238.2](https://github.com/goatherdai/yaah/compare/v0.238.1...v0.238.2) (2026-11-29)


### Code Refactoring

* **providers:** one Anthropic finish-reason and usage translation (yaah-70ay.4) ([#544](https://github.com/goatherdai/yaah/issues/544)) ([cbef430](https://github.com/goatherdai/yaah/commit/cbef430cd2e54b65a97fb3a0a204afe0b5fcf647))

## [0.238.1](https://github.com/goatherdai/yaah/compare/v0.238.0...v0.238.1) (2026-11-29)


### Bug Fixes

* **harness:** close three context-loss bugs ([#540](https://github.com/goatherdai/yaah/issues/540)) ([8a2ed1b](https://github.com/goatherdai/yaah/commit/8a2ed1b2735f7da757cc4f86bc4e5c700962af89))

## [0.238.0](https://github.com/goatherdai/yaah/compare/v0.237.6...v0.238.0) (2026-11-29)


### Features

* **tui:** input-class rendering — watch fires and pending steer/follow-up rows ([#539](https://github.com/goatherdai/yaah/issues/539)) ([92ed17d](https://github.com/goatherdai/yaah/commit/92ed17d0d5f5521c941f24b460b14a37b7ef29d7))

## [0.237.6](https://github.com/goatherdai/yaah/compare/v0.237.5...v0.237.6) (2026-11-29)


### Code Refactoring

* **json:** one leaf owner for the bounded first-object scan (yaah-70ay.3) ([#538](https://github.com/goatherdai/yaah/issues/538)) ([784e114](https://github.com/goatherdai/yaah/commit/784e114071f2546332bc55e0dc6e36ea29d78055))

## [0.237.5](https://github.com/goatherdai/yaah/compare/v0.237.4...v0.237.5) (2026-11-29)


### Tests

* **tools:** share the linked-worktree fixture and boundary denial across the confinement probes (yaah-aujs) ([#536](https://github.com/goatherdai/yaah/issues/536)) ([c6ce8dc](https://github.com/goatherdai/yaah/commit/c6ce8dc3f4e081c8757fee015e0b403e51c7c486))

## [0.237.4](https://github.com/goatherdai/yaah/compare/v0.237.3...v0.237.4) (2026-11-29)


### Bug Fixes

* **harness:** close five ergonomics bugs ([#532](https://github.com/goatherdai/yaah/issues/532)) ([6cb914f](https://github.com/goatherdai/yaah/commit/6cb914f6b60f3a20494c5833a908432277cd2b5d))

## [0.237.3](https://github.com/goatherdai/yaah/compare/v0.237.2...v0.237.3) (2026-11-29)


### Bug Fixes

* **delegate:** dispatch prompts rewrite host-absolute workspace paths to repo-relative (yaah-ypqn) ([#530](https://github.com/goatherdai/yaah/issues/530)) ([c0ee437](https://github.com/goatherdai/yaah/commit/c0ee437829fcb451d8a0f53007347eaca156bcb3))

## [0.237.2](https://github.com/goatherdai/yaah/compare/v0.237.1...v0.237.2) (2026-11-29)


### Tests

* **runner:** pin that resolveSubAgentConfinement attaches the scratch env (yaah-90zc) ([#531](https://github.com/goatherdai/yaah/issues/531)) ([f1f9b0c](https://github.com/goatherdai/yaah/commit/f1f9b0c85776a12e180ccc976053e13e828c5b8b))

## [0.237.1](https://github.com/goatherdai/yaah/compare/v0.237.0...v0.237.1) (2026-11-29)


### Tests

* **tools:** corrected confined go_test/staticcheck probe for the dispatch lane (yaah-1006) ([#528](https://github.com/goatherdai/yaah/issues/528)) ([ae308ad](https://github.com/goatherdai/yaah/commit/ae308addb2f23ed3decf1c1ff177e4bd2f31a9e9))

## [0.237.0](https://github.com/goatherdai/yaah/compare/v0.236.0...v0.237.0) (2026-11-29)


### Features

* **tui:** activity-line seam, full-width prompt pin, framed conversation (yaah-1616.2) ([#522](https://github.com/goatherdai/yaah/issues/522)) ([06c8c44](https://github.com/goatherdai/yaah/commit/06c8c44b0bdfd91fdca5a5a33bd71aa0a6b9f3de))

## [0.236.0](https://github.com/goatherdai/yaah/compare/v0.235.3...v0.236.0) (2026-11-29)


### Features

* **dispatch:** work units target named and discovered repos ([#519](https://github.com/goatherdai/yaah/issues/519)) ([30f4204](https://github.com/goatherdai/yaah/commit/30f42047eb7758a4bcf45550128a0089f6449605))


### Bug Fixes

* **dispatch:** follow-up hardening for work-unit repo discovery ([#525](https://github.com/goatherdai/yaah/issues/525)) ([9a1b2f3](https://github.com/goatherdai/yaah/commit/9a1b2f3d829834d056f65412aa04c71a314447b6))
* **supervision:** close the generation before the halt stop capture; pin chained-revert context lifetime ([#523](https://github.com/goatherdai/yaah/issues/523)) ([e806d10](https://github.com/goatherdai/yaah/commit/e806d102c0b955e2aeff5e125e86e7d730361afc))

## [0.235.3](https://github.com/goatherdai/yaah/compare/v0.235.2...v0.235.3) (2026-11-29)


### Bug Fixes

* **supervision:** close the redirect claim window at sequence teardown (yaah-v7ce) ([#516](https://github.com/goatherdai/yaah/issues/516)) ([040bccb](https://github.com/goatherdai/yaah/commit/040bccb1a858c2ffc4d69a7cb107fd026254a8d5))

## [0.235.2](https://github.com/goatherdai/yaah/compare/v0.235.1...v0.235.2) (2026-11-29)


### Bug Fixes

* **dispatch:** never delete an untracked parent path on settle (yaah-3gxh) ([#514](https://github.com/goatherdai/yaah/issues/514)) ([a097f44](https://github.com/goatherdai/yaah/commit/a097f44f1d5639d9e938143578fff0b295fd457b))
* **pipeline:** carry the loop cap's truncation verdict on ToolResult (yaah-icem) ([#517](https://github.com/goatherdai/yaah/issues/517)) ([49cf342](https://github.com/goatherdai/yaah/commit/49cf3425ebc51c3734deeaf9278d47ee0cadb864))

## [0.235.1](https://github.com/goatherdai/yaah/compare/v0.235.0...v0.235.1) (2026-11-29)


### Bug Fixes

* **pipeline:** intent_loop stops steering a coordinator, and progress now requires evidence (yaah-3mxp) ([#512](https://github.com/goatherdai/yaah/issues/512)) ([99f1b85](https://github.com/goatherdai/yaah/commit/99f1b854e393880b4d97dd124ec5d59f2dff8802))

## [0.235.0](https://github.com/goatherdai/yaah/compare/v0.234.0...v0.235.0) (2026-11-29)


### Features

* **dispatch:** per-dispatch work-unit routing ([#511](https://github.com/goatherdai/yaah/issues/511)) ([0bee88d](https://github.com/goatherdai/yaah/commit/0bee88db7e42a66b74281fd28c12be8000b16d03))

## [0.234.0](https://github.com/goatherdai/yaah/compare/v0.233.3...v0.234.0) (2026-11-29)


### Features

* **dispatch:** work-unit root worktrees for subagent dispatch ([#508](https://github.com/goatherdai/yaah/issues/508)) ([aaeaeeb](https://github.com/goatherdai/yaah/commit/aaeaeebf932c7b0fcfea251641b4b51ab7d5ef2d))


### Bug Fixes

* **jail:** refuse nested confinement trampolines (yaah-nbk1) ([#509](https://github.com/goatherdai/yaah/issues/509)) ([9d6ac82](https://github.com/goatherdai/yaah/commit/9d6ac82fd5d8026713295fb9f648539677396318))

## [0.233.3](https://github.com/goatherdai/yaah/compare/v0.233.2...v0.233.3) (2026-11-28)


### Bug Fixes

* **prune:** gate soft-prune on context pressure — stop stubbing results at 2% of the window (yaah-waxn.3) ([#506](https://github.com/goatherdai/yaah/issues/506)) ([f48684f](https://github.com/goatherdai/yaah/commit/f48684ffcd8b4f1a6cbc5d790863e15797765d7c))

## [0.233.2](https://github.com/goatherdai/yaah/compare/v0.233.1...v0.233.2) (2026-11-28)


### Bug Fixes

* **acpclient:** route external ACP agent permission requests through the session approval bridge (yaah-mow8 PR B) ([#503](https://github.com/goatherdai/yaah/issues/503)) ([64be536](https://github.com/goatherdai/yaah/commit/64be53696d9998afd3ff10943505c7436bb86f6d))

## [0.233.1](https://github.com/goatherdai/yaah/compare/v0.233.0...v0.233.1) (2026-11-28)


### Bug Fixes

* **tool-lifecycle:** a cancelled tool end is cancelled in every live view and never a trace failure (yaah-77f1.3) ([#502](https://github.com/goatherdai/yaah/issues/502)) ([b8b8c64](https://github.com/goatherdai/yaah/commit/b8b8c642ebfbecbee102573841d8fab1148b005c))

## [0.233.0](https://github.com/goatherdai/yaah/compare/v0.232.0...v0.233.0) (2026-11-28)


### Features

* **tui:** per-block inspection — Ctrl+O toggles the block at the top of the view; expanded blocks show the full arguments (yaah-77f1 child 6) ([#497](https://github.com/goatherdai/yaah/issues/497)) ([81f3aa3](https://github.com/goatherdai/yaah/commit/81f3aa3c6f3ca2a0938cc14a202a7c23db535b97))


### Bug Fixes

* **acpclient:** deny external ACP agent permission requests by default (yaah-mow8 PR A) ([#498](https://github.com/goatherdai/yaah/issues/498)) ([53f3c74](https://github.com/goatherdai/yaah/commit/53f3c7450d56a69153d4ac54b24d235ba9d8114b))

## [0.232.0](https://github.com/goatherdai/yaah/compare/v0.231.1...v0.232.0) (2026-11-28)


### Features

* **tui:** parallel-aware activity — the Tool overlay is derived from the in-flight set (yaah-77f1 child 5) ([#496](https://github.com/goatherdai/yaah/issues/496)) ([73a82e2](https://github.com/goatherdai/yaah/commit/73a82e23587c6cb9595029ad516f02cbcd850e0d))

## [0.231.1](https://github.com/goatherdai/yaah/compare/v0.231.0...v0.231.1) (2026-11-28)


### Bug Fixes

* **workflow:** consume stored completions before Block arms ([#494](https://github.com/goatherdai/yaah/issues/494)) ([250a087](https://github.com/goatherdai/yaah/commit/250a087136362a095bd46493a8fc3f04168c7c00))

## [0.231.0](https://github.com/goatherdai/yaah/compare/v0.230.5...v0.231.0) (2026-11-28)


### Features

* **agent:** recover tool panics, publish start+end for calls the engine never runs, stamp turn id on tool events (yaah-77f1 slice B, child 7) ([#492](https://github.com/goatherdai/yaah/issues/492)) ([8c5d799](https://github.com/goatherdai/yaah/commit/8c5d7992019665fdc8baca3ee093ca6daf7cafad))

## [0.230.5](https://github.com/goatherdai/yaah/compare/v0.230.4...v0.230.5) (2026-11-28)


### Bug Fixes

* **pubsub:** cap each subscriber's share of the must-deliver budget (yaah-bjq1) ([#490](https://github.com/goatherdai/yaah/issues/490)) ([c2db200](https://github.com/goatherdai/yaah/commit/c2db2005435359025e3acc53f13f2748492bee9d))

## [0.230.4](https://github.com/goatherdai/yaah/compare/v0.230.3...v0.230.4) (2026-11-28)


### Code Refactoring

* **pipeline:** one stripCalls owner for synthesized tool failures ([#488](https://github.com/goatherdai/yaah/issues/488)) ([075acff](https://github.com/goatherdai/yaah/commit/075acff1e5c10d0b953156531063217e52970e43))

## [0.230.3](https://github.com/goatherdai/yaah/compare/v0.230.2...v0.230.3) (2026-11-28)


### Bug Fixes

* **mcp:** detect framing after leading whitespace on the stdio server (yaah-czzd) ([#486](https://github.com/goatherdai/yaah/issues/486)) ([52a53b9](https://github.com/goatherdai/yaah/commit/52a53b960488ff983f100483e954df2ac9e2a90d))

## [0.230.2](https://github.com/goatherdai/yaah/compare/v0.230.1...v0.230.2) (2026-11-28)


### Code Refactoring

* **textclip:** retire local UTF-8 cut loops ([#479](https://github.com/goatherdai/yaah/issues/479)) ([11ad722](https://github.com/goatherdai/yaah/commit/11ad722ddf778ec7c489da88ab3dfc792f39d801))

## [0.230.1](https://github.com/goatherdai/yaah/compare/v0.230.0...v0.230.1) (2026-11-28)


### Bug Fixes

* **acp:** use jsonrpc wire types in client_request test ([#484](https://github.com/goatherdai/yaah/issues/484)) ([a2d564b](https://github.com/goatherdai/yaah/commit/a2d564bfca07e7b5ca9f27e1d346cadaceedfc22))

## [0.230.0](https://github.com/goatherdai/yaah/compare/v0.229.2...v0.230.0) (2026-11-28)


### Features

* **textclip:** single owner for UTF-8-safe bounded cuts ([#478](https://github.com/goatherdai/yaah/issues/478)) ([c01805a](https://github.com/goatherdai/yaah/commit/c01805a887180b55b37f4f5b2b4f3169c86e70ab))

## [0.229.2](https://github.com/goatherdai/yaah/compare/v0.229.1...v0.229.2) (2026-11-28)


### Code Refactoring

* **acp:** unify outbound client request lifecycle ([#477](https://github.com/goatherdai/yaah/issues/477)) ([ab1c750](https://github.com/goatherdai/yaah/commit/ab1c7506679e50c02304b3c9ccf79f6dbf7d0d7b))


### Tests

* **agent:** make the outcome fixture outlast the coarsest CI clock (yaah-9pch) ([#481](https://github.com/goatherdai/yaah/issues/481)) ([2b8a8af](https://github.com/goatherdai/yaah/commit/2b8a8af31b9d8f7ce5097fa1aade26e76e170951))

## [0.229.1](https://github.com/goatherdai/yaah/compare/v0.229.0...v0.229.1) (2026-11-28)


### Bug Fixes

* **web:** bound SSE writes and surface broker drop counts (yaah-zdzm) ([#475](https://github.com/goatherdai/yaah/issues/475)) ([5a8d2bd](https://github.com/goatherdai/yaah/commit/5a8d2bdb0c18bc34206eda5c5dbef28a65e97420))


### Code Refactoring

* **mcp,acp:** extract shared internal/jsonrpc wire layer (yaah-71yi) ([#476](https://github.com/goatherdai/yaah/issues/476)) ([a7fb02a](https://github.com/goatherdai/yaah/commit/a7fb02a57063dcf4580b5cf357da2d4750833d6f))

## [0.229.0](https://github.com/goatherdai/yaah/compare/v0.228.3...v0.229.0) (2026-11-28)


### Features

* **agent:** persist a structured tool outcome; TUI resume renders from it, never from text (yaah-77f1 slice B, child 3) ([#473](https://github.com/goatherdai/yaah/issues/473)) ([4c0f31b](https://github.com/goatherdai/yaah/commit/4c0f31bad09b5458a340252bff3b02df3a5c93cd))

## [0.228.3](https://github.com/goatherdai/yaah/compare/v0.228.2...v0.228.3) (2026-11-28)


### Code Refactoring

* **tui:** replace tool-loss state with one per-turn ledger (yaah-ol3r) ([#471](https://github.com/goatherdai/yaah/issues/471)) ([2d04396](https://github.com/goatherdai/yaah/commit/2d043968627c6f7720dd6096907e3befe6dcff00))

## [0.228.2](https://github.com/goatherdai/yaah/compare/v0.228.1...v0.228.2) (2026-11-28)


### Bug Fixes

* **tui:** attribute dropped tool updates and honour end-before-start (yaah-77f1 slice A, child 2) ([#469](https://github.com/goatherdai/yaah/issues/469)) ([d32a30a](https://github.com/goatherdai/yaah/commit/d32a30af6854cafe0e483d2dd2a38cba9ea64bbd))

## [0.228.1](https://github.com/goatherdai/yaah/compare/v0.228.0...v0.228.1) (2026-11-28)


### Bug Fixes

* **tui:** session-unique tool-call identity and state-aware settlement (yaah-77f1 slice A) ([#467](https://github.com/goatherdai/yaah/issues/467)) ([7083db5](https://github.com/goatherdai/yaah/commit/7083db53469b1fa3b7ce49db0cf97ae3eef0c7d0))

## [0.228.0](https://github.com/goatherdai/yaah/compare/v0.227.0...v0.228.0) (2026-11-28)


### Features

* **tui:** conversation scrollbar — window-relative thumb over the painted rows (yaah-74ff.1) ([#465](https://github.com/goatherdai/yaah/issues/465)) ([f7c6729](https://github.com/goatherdai/yaah/commit/f7c67294abb32e165ac30c86b1889179614a1a16))

## [0.227.0](https://github.com/goatherdai/yaah/compare/v0.226.0...v0.227.0) (2026-11-28)


### Features

* **parity:** TUI :roles/:login/:logout/:mcp handlers + REPL /model (yaah-n8n8, yaah-3ngx) ([#463](https://github.com/goatherdai/yaah/issues/463)) ([b17a3be](https://github.com/goatherdai/yaah/commit/b17a3be5b9b81240eeb8cd8cd93906c53923b404))

## [0.226.0](https://github.com/goatherdai/yaah/compare/v0.225.2...v0.226.0) (2026-11-28)


### Features

* **tui:** stop UX — halt classification, Esc arming, stop echo, Ctrl-C dialog (yaah-ny97) ([#461](https://github.com/goatherdai/yaah/issues/461)) ([0c50ecf](https://github.com/goatherdai/yaah/commit/0c50ecf8ec40158691e012b2cba37364c0097933))

## [0.225.2](https://github.com/goatherdai/yaah/compare/v0.225.1...v0.225.2) (2026-11-28)


### Bug Fixes

* **process:** close the process manager on session teardown and kill the whole tree on POSIX (yaah-i1c1) ([#459](https://github.com/goatherdai/yaah/issues/459)) ([a577c5d](https://github.com/goatherdai/yaah/commit/a577c5d0d74734f253f54807168e5c0045c900b4))

## [0.225.1](https://github.com/goatherdai/yaah/compare/v0.225.0...v0.225.1) (2026-11-28)


### Bug Fixes

* **tui:** stop wake-started turns from the TUI (yaah-l2z1) ([#457](https://github.com/goatherdai/yaah/issues/457)) ([7e71937](https://github.com/goatherdai/yaah/commit/7e71937a57025a34944635576a1c5294789a48e2))

## [0.225.0](https://github.com/goatherdai/yaah/compare/v0.224.1...v0.225.0) (2026-11-27)


### Features

* **acpclient:** drive external ACP agents as subagent/workflow backends ([#453](https://github.com/goatherdai/yaah/issues/453)) ([0e9ac14](https://github.com/goatherdai/yaah/commit/0e9ac144ef132748869c3af340bbac44308f1e31))

## [0.224.1](https://github.com/goatherdai/yaah/compare/v0.224.0...v0.224.1) (2026-11-27)


### Bug Fixes

* **tui:** consume the wheel and paint the pane's chrome background ([#452](https://github.com/goatherdai/yaah/issues/452)) ([86d51e4](https://github.com/goatherdai/yaah/commit/86d51e4906d842f200bbb0d36ba7470c7484d19a))

## [0.224.0](https://github.com/goatherdai/yaah/compare/v0.223.0...v0.224.0) (2026-11-27)


### Features

* **tui:** distinct icons and colors for every built-in tool (yaah-ubkc) ([#447](https://github.com/goatherdai/yaah/issues/447)) ([3e74254](https://github.com/goatherdai/yaah/commit/3e7425430f2fcbd273a9dba94f6fe2d43e7a744d))

## [0.223.0](https://github.com/goatherdai/yaah/compare/v0.222.2...v0.223.0) (2026-11-27)


### Features

* **tui:** header padding row and a separator rule under the prompt pin ([#448](https://github.com/goatherdai/yaah/issues/448)) ([4cbd615](https://github.com/goatherdai/yaah/commit/4cbd6151cc6cd2d20505de524c27115371b17b72))

## [0.222.2](https://github.com/goatherdai/yaah/compare/v0.222.1...v0.222.2) (2026-11-27)


### Code Refactoring

* **tui:** differential transcript painter (yaah-1bxl T3) ([#446](https://github.com/goatherdai/yaah/issues/446)) ([a39ed45](https://github.com/goatherdai/yaah/commit/a39ed4541327839eeb55236a3d04428f7970ca35))

## [0.222.1](https://github.com/goatherdai/yaah/compare/v0.222.0...v0.222.1) (2026-11-27)


### Bug Fixes

* **tools:** make Belt and Registry safe for concurrent tool calls (yaah-2ke5) ([#444](https://github.com/goatherdai/yaah/issues/444)) ([afb3ea6](https://github.com/goatherdai/yaah/commit/afb3ea6436d94ce6b99f9fed1035cb84ddc42cd5))

## [0.222.0](https://github.com/goatherdai/yaah/compare/v0.221.1...v0.222.0) (2026-11-27)


### Features

* **tui:** windowed transcript painting, incremental text appends, compaction stubs (yaah-30t6 T2) ([#439](https://github.com/goatherdai/yaah/issues/439)) ([7c0d494](https://github.com/goatherdai/yaah/commit/7c0d49427165df5d6376380e3cb73231f959bab5))


### Documentation

* **agents:** keep thread resolution with the reviewer on rejections ([#442](https://github.com/goatherdai/yaah/issues/442)) ([442560b](https://github.com/goatherdai/yaah/commit/442560b3219c99f5a39760f7bb51cb4c57fa66ed))

## [0.221.1](https://github.com/goatherdai/yaah/compare/v0.221.0...v0.221.1) (2026-11-27)


### Documentation

* **agents:** record the review-fix protocol ([#440](https://github.com/goatherdai/yaah/issues/440)) ([789a524](https://github.com/goatherdai/yaah/commit/789a524853d8291b64becdd30ee14cffc6ac8207))

## [0.221.0](https://github.com/goatherdai/yaah/compare/v0.220.3...v0.221.0) (2026-11-26)


### Features

* **tui:** adaptive render throttle and bounded event backpressure (yaah-30t6 T1) ([#437](https://github.com/goatherdai/yaah/issues/437)) ([5f3081e](https://github.com/goatherdai/yaah/commit/5f3081eb97222d90724482193637f164efd9953a))

## [0.220.3](https://github.com/goatherdai/yaah/compare/v0.220.2...v0.220.3) (2026-11-26)


### CI / Build

* **review:** pin Robin action to v2.13.5 via direct action step ([#435](https://github.com/goatherdai/yaah/issues/435)) ([66bae40](https://github.com/goatherdai/yaah/commit/66bae409f7b95fe18f41855f4a3775b4d15a340c))

## [0.220.2](https://github.com/goatherdai/yaah/compare/v0.220.1...v0.220.2) (2026-11-26)


### Tests

* **tui:** add the session-scale render gate (yaah-30t6 T0) ([#432](https://github.com/goatherdai/yaah/issues/432)) ([ce01cf1](https://github.com/goatherdai/yaah/commit/ce01cf12156102d8fa7db22bebf08e5a4e7a0a61))

## [0.220.1](https://github.com/goatherdai/yaah/compare/v0.220.0...v0.220.1) (2026-11-26)


### Bug Fixes

* **dispatch:** scope base_ref settlement guidance and pin the durable spelling routes (yaah-witj) ([#430](https://github.com/goatherdai/yaah/issues/430)) ([56a528f](https://github.com/goatherdai/yaah/commit/56a528fbc640e0e32b61c3aa7f1275a7b3594169))

## [0.220.0](https://github.com/goatherdai/yaah/compare/v0.219.1...v0.220.0) (2026-11-26)


### Features

* **delegate:** seed a dispatch worktree at a named ref (yaah-witj increment B) ([#428](https://github.com/goatherdai/yaah/issues/428)) ([baaf75f](https://github.com/goatherdai/yaah/commit/baaf75fefee11889cde16c5295745ff37c5abcb1))

## [0.219.1](https://github.com/goatherdai/yaah/compare/v0.219.0...v0.219.1) (2026-11-26)


### Bug Fixes

* **tools:** make the dispatch-worktree git-write rule explicit (yaah-pvm8) ([#425](https://github.com/goatherdai/yaah/issues/425)) ([111e413](https://github.com/goatherdai/yaah/commit/111e4130b8fb6123b5229d0cbf0319492d07bf4a))

## [0.219.0](https://github.com/goatherdai/yaah/compare/v0.218.1...v0.219.0) (2026-11-25)


### Features

* **output:** raw spool files + honest truncation notices (yaah-vw1v) ([#420](https://github.com/goatherdai/yaah/issues/420)) ([c083525](https://github.com/goatherdai/yaah/commit/c083525931f7444111778457cc61c61ac7e28e6f))

## [0.218.1](https://github.com/goatherdai/yaah/compare/v0.218.0...v0.218.1) (2026-11-25)


### Bug Fixes

* **safety:** deny gate scans verbs, not data arguments (yaah-0lx8) ([#421](https://github.com/goatherdai/yaah/issues/421)) ([3c1e29c](https://github.com/goatherdai/yaah/commit/3c1e29cd408e5d854fe7aa5ff0b5ddeb75dc31ce))

## [0.218.0](https://github.com/goatherdai/yaah/compare/v0.217.0...v0.218.0) (2026-11-25)


### Features

* **reports:** paged lazy retrieval for dispatch reports (yaah-okcl) ([#419](https://github.com/goatherdai/yaah/issues/419)) ([eec636a](https://github.com/goatherdai/yaah/commit/eec636a8fa6c76bfc1af39c3bb027fc356fde897))

## [0.217.0](https://github.com/goatherdai/yaah/compare/v0.216.0...v0.217.0) (2026-11-25)


### Features

* **supervision:** supervisor policy config + headless decider (yaah-0nbb) ([#417](https://github.com/goatherdai/yaah/issues/417)) ([326799f](https://github.com/goatherdai/yaah/commit/326799f872f87d45a285fb7223fdd4209bb821cc))

## [0.216.0](https://github.com/goatherdai/yaah/compare/v0.215.0...v0.216.0) (2026-11-25)


### Features

* **supervision:** intervention records in the dispatch envelope (yaah-vaxv) ([#415](https://github.com/goatherdai/yaah/issues/415)) ([ac7be68](https://github.com/goatherdai/yaah/commit/ac7be68a4aecd6c53749ff881ab036dd0a29079d))

## [0.215.0](https://github.com/goatherdai/yaah/compare/v0.214.0...v0.215.0) (2026-11-25)


### Features

* **supervision:** supervise tool consuming the Batch arbiter (yaah-fy28) ([#412](https://github.com/goatherdai/yaah/issues/412)) ([cc1dc6a](https://github.com/goatherdai/yaah/commit/cc1dc6ae5e59afe3606eb659c57ab649680efa6e))

## [0.214.0](https://github.com/goatherdai/yaah/compare/v0.213.0...v0.214.0) (2026-11-25)


### Features

* **supervision:** revert by construction for supervised dispatches (yaah-ugtl) ([#411](https://github.com/goatherdai/yaah/issues/411)) ([b9edc87](https://github.com/goatherdai/yaah/commit/b9edc876999e42d1828a2e90006313e099aee813))

## [0.213.0](https://github.com/goatherdai/yaah/compare/v0.212.0...v0.213.0) (2026-11-25)


### Features

* **supervision:** Batch tick engine with the shared rules/policy arbiter (yaah-3l34) ([#409](https://github.com/goatherdai/yaah/issues/409)) ([33814e4](https://github.com/goatherdai/yaah/commit/33814e4dc213cab3cbed546eb3231d36a7d4532d))

## [0.212.0](https://github.com/goatherdai/yaah/compare/v0.211.0...v0.212.0) (2026-11-25)


### Features

* **supervision:** budgeted snapshot renderer and locked v1 meta-agent prompt (yaah-wego) ([#407](https://github.com/goatherdai/yaah/issues/407)) ([a857998](https://github.com/goatherdai/yaah/commit/a85799822fee28b0fca2a0d6ff637c1edfb422da))

## [0.211.0](https://github.com/goatherdai/yaah/compare/v0.210.0...v0.211.0) (2026-11-25)


### Features

* **supervision:** decision types and snapshot fields for the supervisor policy (yaah-k0x1) ([#405](https://github.com/goatherdai/yaah/issues/405)) ([ed896ac](https://github.com/goatherdai/yaah/commit/ed896ac51634972e7692c6a201656de75cee6f75))

## [0.210.0](https://github.com/goatherdai/yaah/compare/v0.209.1...v0.210.0) (2026-11-25)


### Features

* **providers:** refresh models.dev snapshot to resolve GLM-5.4 context window ([#402](https://github.com/goatherdai/yaah/issues/402)) ([25c92ee](https://github.com/goatherdai/yaah/commit/25c92ee783e7699e53945404a77be1dbc4e9d8e2))

## [0.209.1](https://github.com/goatherdai/yaah/compare/v0.209.0...v0.209.1) (2026-11-25)


### Bug Fixes

* close PR [#398](https://github.com/goatherdai/yaah/issues/398) review findings - atomic handoff lifecycle, cancel separation, revert safety, per-generation usage keys, failed-seal gate ([#400](https://github.com/goatherdai/yaah/issues/400)) ([2c550cd](https://github.com/goatherdai/yaah/commit/2c550cde70d46f29435cf5ab4f65fd803925d651))

## [0.209.0](https://github.com/goatherdai/yaah/compare/v0.208.0...v0.209.0) (2026-11-24)


### Features

* supervision live-redirect/revert, dispatch seal fix, dep bump, beads init, and in-session mcp tool (yaah-8gxg, yaah-1050.1.3, yaah-981, yaah-skzs) ([#398](https://github.com/goatherdai/yaah/issues/398)) ([2414598](https://github.com/goatherdai/yaah/commit/241459843fad6e1d302dbea40b9e7c3303b663aa))

## [0.208.0](https://github.com/goatherdai/yaah/compare/v0.207.2...v0.208.0) (2026-11-24)


### Features

* **dispatch:** recover work when proposal sealing fails ([#396](https://github.com/goatherdai/yaah/issues/396)) ([efe9f53](https://github.com/goatherdai/yaah/commit/efe9f53848433df4bc8e73a7f3e450228eaa64ad))

## [Unreleased]

### Added
- **Failed-seal recovery**: a seal failure with a durable runtime artifact now surfaces as a `seal_failed` proposal instead of destroying the worktree. `proposal list` includes recovered handles; `recover`/`continue` reseed a fresh worktree from the artifact via `ForkFromFailedSeal`, and `discard` explicitly abandons it.
- **Durable transcript**: worktree dispatches persist the conversation with `PersistAttemptTranscript` before sealing and cite it with `SealOptions.TranscriptID`, so failed seals and restarts keep the conversation. An unencodable/oversized transcript is reported with `TranscriptOmitted` and only `discard` is advertised for the failed seal.

### Changed
- Runtime dependency bumped to `goatherd-runtime v0.26.0`; parity ledger and docs updated.

## [0.207.2](https://github.com/goatherdai/yaah/compare/v0.207.1...v0.207.2) (2026-11-23)


### Documentation

* **dispatch:** steer sub-agents to targeted tests, parent runs full gates ([#394](https://github.com/goatherdai/yaah/issues/394)) ([bb65b66](https://github.com/goatherdai/yaah/commit/bb65b663d63696cc56a7121ab81fcdddb67096a6))

## [0.207.1](https://github.com/goatherdai/yaah/compare/v0.207.0...v0.207.1) (2026-11-23)


### Bug Fixes

* **acp:** keep synthetic tool carriers out of resumed model context ([#391](https://github.com/goatherdai/yaah/issues/391)) ([b3873d6](https://github.com/goatherdai/yaah/commit/b3873d6efb4b4b299f87707151689dfa33ce49a9))

## [0.207.0](https://github.com/goatherdai/yaah/compare/v0.206.6...v0.207.0) (2026-11-23)


### Features

* **supervision:** read-only per-agent effect snapshot (yaah-1050.1.1) ([#389](https://github.com/goatherdai/yaah/issues/389)) ([d880f68](https://github.com/goatherdai/yaah/commit/d880f684e4afc43df1de993359d27e79af2d7e08))

## [0.206.6](https://github.com/goatherdai/yaah/compare/v0.206.5...v0.206.6) (2026-11-23)


### Bug Fixes

* **tools:** close the RecordingTool evidence window (yaah-1615) ([#387](https://github.com/goatherdai/yaah/issues/387)) ([9fe1f22](https://github.com/goatherdai/yaah/commit/9fe1f22e82ac2388ccc903d1d7e44b8f9864f285))

## [0.206.5](https://github.com/goatherdai/yaah/compare/v0.206.4...v0.206.5) (2026-11-23)


### Bug Fixes

* **dispatch:** cover container and background lanes in guard-denial reporting ([#384](https://github.com/goatherdai/yaah/issues/384)) ([6316ca0](https://github.com/goatherdai/yaah/commit/6316ca082b8cfd92e82f569b9756600422179968))

## [0.206.4](https://github.com/goatherdai/yaah/compare/v0.206.3...v0.206.4) (2026-11-23)


### Bug Fixes

* **dispatch:** report supervisor guard denials in sub-agent envelopes ([#382](https://github.com/goatherdai/yaah/issues/382)) ([9b0f113](https://github.com/goatherdai/yaah/commit/9b0f11371c7cee295a3a67d25ff159b07b8f65b2))

## [0.206.3](https://github.com/goatherdai/yaah/compare/v0.206.2...v0.206.3) (2026-11-23)


### Documentation

* brag the workflow DSL, add parity audits and a bead-to-PR workflow spec ([#380](https://github.com/goatherdai/yaah/issues/380)) ([7086d73](https://github.com/goatherdai/yaah/commit/7086d734fe2704f8eb94d3d605d476f2cba9bd10))

## [0.206.2](https://github.com/goatherdai/yaah/compare/v0.206.1...v0.206.2) (2026-11-23)


### Bug Fixes

* **acp:** load the model picker lazily so session/new always carries it ([#378](https://github.com/goatherdai/yaah/issues/378)) ([61e140b](https://github.com/goatherdai/yaah/commit/61e140be1a33f0bf40ce402df320bdd9f92746dd))

## [0.206.1](https://github.com/goatherdai/yaah/compare/v0.206.0...v0.206.1) (2026-11-23)


### Bug Fixes

* **resume:** dedupe tool results, harden the persist guard, and bump tviewmd/goatherd-runtime ([#376](https://github.com/goatherdai/yaah/issues/376)) ([3a12738](https://github.com/goatherdai/yaah/commit/3a12738ea76e1f3343018859d9410e90a03a7a86))

## [0.206.0](https://github.com/goatherdai/yaah/compare/v0.205.0...v0.206.0) (2026-11-23)


### Features

* **dispatch:** per-attempt evidence and dispatch-boundary retry (yaah-i5k8, yaah-dgkh) ([#369](https://github.com/goatherdai/yaah/issues/369)) ([d2a5c6a](https://github.com/goatherdai/yaah/commit/d2a5c6a65800707e12ab2c3efd42707c6e80c272))

## [0.205.0](https://github.com/goatherdai/yaah/compare/v0.204.2...v0.205.0) (2026-11-23)


### Features

* **tui:** render conversation history on session resume ([#373](https://github.com/goatherdai/yaah/issues/373)) ([54eeecf](https://github.com/goatherdai/yaah/commit/54eeecf6742af701b59a9c3a2ceba1473ebb2c5f))

## [0.204.2](https://github.com/goatherdai/yaah/compare/v0.204.1...v0.204.2) (2026-11-23)


### Code Refactoring

* **workflow:** extract trace, join, and ready sub-ledgers from Run ([#370](https://github.com/goatherdai/yaah/issues/370)) ([87c2673](https://github.com/goatherdai/yaah/commit/87c2673351e2d9cc312d82a96029d77f0b7e9728))

## [0.204.1](https://github.com/goatherdai/yaah/compare/v0.204.0...v0.204.1) (2026-11-23)


### Documentation

* **parity:** complete the Shepherd↔yaah supervision parity epic ([#365](https://github.com/goatherdai/yaah/issues/365)) ([b8eb472](https://github.com/goatherdai/yaah/commit/b8eb47256be25a18f2f1f683382e8a60b765c6c4))

## [0.204.0](https://github.com/goatherdai/yaah/compare/v0.203.1...v0.204.0) (2026-11-22)


### Features

* **workflow:** enforce per-node timeout in the scheduler ([#361](https://github.com/goatherdai/yaah/issues/361)) ([9077f01](https://github.com/goatherdai/yaah/commit/9077f0104778229b41c9c01d750771980b6cc4a6))

## [0.203.1](https://github.com/goatherdai/yaah/compare/v0.203.0...v0.203.1) (2026-11-22)


### Bug Fixes

* **supervision:** cite the confinement the worktree run actually had ([#359](https://github.com/goatherdai/yaah/issues/359)) ([6cc4b5a](https://github.com/goatherdai/yaah/commit/6cc4b5a776916f7f2dd4d5cfa56c81154f249379))

## [0.203.0](https://github.com/goatherdai/yaah/compare/v0.202.0...v0.203.0) (2026-11-22)


### Features

* **supervision:** tie the worktree settlement lane to the plan digest ([#356](https://github.com/goatherdai/yaah/issues/356)) ([6d484a1](https://github.com/goatherdai/yaah/commit/6d484a13f3c73c610035124d453779c8fa375c6d))

## [0.202.0](https://github.com/goatherdai/yaah/compare/v0.201.0...v0.202.0) (2026-11-22)


### Features

* **supervision:** unify jail + settlement authority behind a digest-citable PermissionPlan ([#353](https://github.com/goatherdai/yaah/issues/353)) ([9494cf1](https://github.com/goatherdai/yaah/commit/9494cf1dd65c3e15c1cd380c01974b86511e1d5e))

## [0.201.0](https://github.com/goatherdai/yaah/compare/v0.200.3...v0.201.0) (2026-11-22)


### Features

* **tui:** run a workflow spec from :workflow run ([#350](https://github.com/goatherdai/yaah/issues/350)) ([e439eb2](https://github.com/goatherdai/yaah/commit/e439eb2d0ac5f3a9f15803e6dddbe8fdf08cbc2a))

## [0.200.3](https://github.com/goatherdai/yaah/compare/v0.200.2...v0.200.3) (2026-11-22)


### Bug Fixes

* **resume:** drop duplicate tool results and prevent re-persisting them ([#348](https://github.com/goatherdai/yaah/issues/348)) ([39ea58b](https://github.com/goatherdai/yaah/commit/39ea58b85ffab89c79756d147cf99bec198edebf))

## [0.200.2](https://github.com/goatherdai/yaah/compare/v0.200.1...v0.200.2) (2026-11-22)


### Bug Fixes

* **tools:** dedupe the glob truncation footer and clarify the empty-match count ([#344](https://github.com/goatherdai/yaah/issues/344)) ([4293a33](https://github.com/goatherdai/yaah/commit/4293a33f25401b954682d99e07689289e2b0f74c))

## [0.200.1](https://github.com/goatherdai/yaah/compare/v0.200.0...v0.200.1) (2026-11-22)


### Bug Fixes

* **beads:** restore v1.3.1 git hooks and correct the dev-issue export comment ([#345](https://github.com/goatherdai/yaah/issues/345)) ([7e27b59](https://github.com/goatherdai/yaah/commit/7e27b59452ad6e8468cd4d300d12c49a4ab85d5b))
* **providers:** attribute fallback errors to the serving provider and trim foreign history on thinking-mode swap ([#341](https://github.com/goatherdai/yaah/issues/341)) ([1f3b9b6](https://github.com/goatherdai/yaah/commit/1f3b9b6b85767eaf06d34024fa0e8ee4173ddda6))

## [0.200.0](https://github.com/goatherdai/yaah/compare/v0.199.4...v0.200.0) (2026-11-22)


### Features

* **supervision:** per-role shell-command allowlist for the blocking sub-agent guard ([#340](https://github.com/goatherdai/yaah/issues/340)) ([4fc4552](https://github.com/goatherdai/yaah/commit/4fc455298e0353dc0df98590758581ba89c2632e))

## [0.199.4](https://github.com/goatherdai/yaah/compare/v0.199.3...v0.199.4) (2026-11-20)


### Bug Fixes

* **tui:** rank exact command matches first in the : typeahead ([#338](https://github.com/goatherdai/yaah/issues/338)) ([ef2e6d6](https://github.com/goatherdai/yaah/commit/ef2e6d6c4b88b6f4444f14aefec7521710fbdec3))

## [0.199.3](https://github.com/goatherdai/yaah/compare/v0.199.2...v0.199.3) (2026-11-20)


### Bug Fixes

* **tui:** let Enter accept the highlighted :command typeahead row ([#336](https://github.com/goatherdai/yaah/issues/336)) ([a12cd6f](https://github.com/goatherdai/yaah/commit/a12cd6fa06a6c497de81cb6f9835d66ff40cdcd5))

## [0.199.2](https://github.com/goatherdai/yaah/compare/v0.199.1...v0.199.2) (2026-11-20)


### Bug Fixes

* **tui:** make the : command menu show the full palette ([#334](https://github.com/goatherdai/yaah/issues/334)) ([704e801](https://github.com/goatherdai/yaah/commit/704e801694a43ccdb958d50c5c96223399e7592b))

## [0.199.1](https://github.com/goatherdai/yaah/compare/v0.199.0...v0.199.1) (2026-11-20)


### Bug Fixes

* **janitor:** make --force lift the age gate instead of disabling reclamation ([#332](https://github.com/goatherdai/yaah/issues/332)) ([7fb35ea](https://github.com/goatherdai/yaah/commit/7fb35eaca57d4f4861bf74d078b0d403639f8600))

## [0.199.0](https://github.com/goatherdai/yaah/compare/v0.198.1...v0.199.0) (2026-11-20)


### Features

* **janitor:** reclamation mode (`janitor run`) + doctor integration (J2+J3) ([4adf06e](https://github.com/goatherdai/yaah/commit/4adf06e4d01e8755d44b423994523007f6635670))


### Bug Fixes

* **janitor:** address review — TOCTOU re-verification, safe defaults, audit trail ([55519e0](https://github.com/goatherdai/yaah/commit/55519e08b56f2f59fd57040777cde89cd381d576))
* **janitor:** age test fixtures via the directory, not the .git file ([adab70d](https://github.com/goatherdai/yaah/commit/adab70dcdbe4546c9a24c75b68fb85fb8d79d0a2))
* **janitor:** decide worktree ownership by filesystem identity, not path strings ([b3a03c3](https://github.com/goatherdai/yaah/commit/b3a03c30a4322fc1b958aac7ee38a4fc21f936d1))
* **janitor:** re-verify liveness through symlinked-platform orphan case ([c86f360](https://github.com/goatherdai/yaah/commit/c86f3604d295e060b35df04577242451daa46787))

## [0.198.1](https://github.com/goatherdai/yaah/compare/v0.198.0...v0.198.1) (2026-11-20)


### Bug Fixes

* **workflow:** remove doc comments stranded by the ledger extraction ([47ecbeb](https://github.com/goatherdai/yaah/commit/47ecbeb0467827a9282f61a53ae751356fdac0ae))


### Code Refactoring

* **workflow:** extract Run proposal and instance ledgers ([4973a0e](https://github.com/goatherdai/yaah/commit/4973a0e79e04e1fc2f8cbb1da3be743ccc0ba422))
* **workflow:** extract Run proposal and instance ledgers ([db1aaf1](https://github.com/goatherdai/yaah/commit/db1aaf1d96b5056651f6e95bf4aff8d3658a2c7f))

## [0.198.0](https://github.com/goatherdai/yaah/compare/v0.197.1...v0.198.0) (2026-11-19)


### Features

* **janitor:** residue classifier + `yaah janitor scan` (J1, read-only) ([a90d16e](https://github.com/goatherdai/yaah/commit/a90d16e117f4e789ad6394270a1049e7774d1fea))
* **janitor:** residue classifier + `yaah janitor scan` (J1, read-only) ([7ff18bd](https://github.com/goatherdai/yaah/commit/7ff18bd93d7843ffc03c92e4e034151e437d1376))


### Bug Fixes

* **janitor:** address review — safe set is terminal + worktree-shaped, read-only scan ([143b576](https://github.com/goatherdai/yaah/commit/143b576edc9075202ea0dea20030920f69aeb268))
* **workflow:** clean up doc comments left by the file split ([bcae8f9](https://github.com/goatherdai/yaah/commit/bcae8f98241aee76d7dee89990f97aa2a73006d1))
* **workflow:** make the artifact path test portable to Windows ([6440f02](https://github.com/goatherdai/yaah/commit/6440f0278cda4d360b9e13f475203ea76836d31f))


### Code Refactoring

* **workflow:** split the two largest files and tidy artifact paths ([b12868a](https://github.com/goatherdai/yaah/commit/b12868a11692c37f4d31cc3b19a0a6c5f37c8afc))
* **workflow:** split the two largest files and tidy artifact paths ([e56baa3](https://github.com/goatherdai/yaah/commit/e56baa38e9739c2fe3ac33f0c82c76f8a15bceae))

## [0.197.1](https://github.com/goatherdai/yaah/compare/v0.197.0...v0.197.1) (2026-11-19)


### Code Refactoring

* drop the legacy CLI spellings and config-key fallbacks ([234466a](https://github.com/goatherdai/yaah/commit/234466a3de8f033c564d0efd73e4e0180ec0cb9a))
* rename shepherd to goatherd across yaah ([56c4393](https://github.com/goatherdai/yaah/commit/56c4393035229b99466135b8ffb66f334a5364e4))
* rename shepherd to goatherd across yaah ([e85c6eb](https://github.com/goatherdai/yaah/commit/e85c6eb126130919d0892e033b99ab1eff5ba5c1))

## [0.197.0](https://github.com/goatherdai/yaah/compare/v0.196.0...v0.197.0) (2026-11-19)


### Features

* **deps:** bump goatherd-kernel to the tagged v0.22.0 ([816e379](https://github.com/goatherdai/yaah/commit/816e379d9b9ac48b5a7f089afccbcb6a3d84d482))
* **deps:** bump goatherd-kernel to the tagged v0.22.0 ([ef32622](https://github.com/goatherdai/yaah/commit/ef326229a0f3f88dcfb33c14732b91a96e19aff5))


### Documentation

* workflow subsystem architecture audit ([c3fc397](https://github.com/goatherdai/yaah/commit/c3fc39742b86a8ee118d013735dd2794f60012ad))

## [0.196.0](https://github.com/goatherdai/yaah/compare/v0.195.6...v0.196.0) (2026-11-19)


### Features

* trace backend config — shepherd_trace stanza + tracestore seam (Phase 2) ([71aab8d](https://github.com/goatherdai/yaah/commit/71aab8d155ae6bb8c5884ce18f3caca6c14ca015))
* trace backend config — shepherd_trace stanza + tracestore seam (Phase 2) ([6a2e849](https://github.com/goatherdai/yaah/commit/6a2e849c792428ea366b0564d192f8144a3d9ae7))


### Bug Fixes

* **review:** redact PG DSN credentials in Describe(); PR-316 review fixes ([de8874f](https://github.com/goatherdai/yaah/commit/de8874f8b15a6a0b6bdda03e31eb4f726961d32c))


### Code Refactoring

* **workflow:** alias resolved enums to their authoring types ([b7b51c2](https://github.com/goatherdai/yaah/commit/b7b51c2f9dab36429facb047d69fc6f929c8c1d1))
* **workflow:** alias resolved enums to their authoring types ([235aa17](https://github.com/goatherdai/yaah/commit/235aa17c5c9416597a213140d75a451283e4765d))

## [0.195.6](https://github.com/goatherdai/yaah/compare/v0.195.5...v0.195.6) (2026-11-19)


### Bug Fixes

* **tools:** share context keys with the engine across the move ([4c28243](https://github.com/goatherdai/yaah/commit/4c28243945548b4aceda3d9d5cbcd8b7309fb48f))


### Code Refactoring

* **agent:** decouple the loop and pipeline from built-in tools ([e927533](https://github.com/goatherdai/yaah/commit/e927533129510fdc5015fffe3e212b9fed131c2a))
* **agent:** decouple the loop and pipeline from built-in tools ([0c178d3](https://github.com/goatherdai/yaah/commit/0c178d3647adefd79882eb7184da3676acb49439))

## [0.195.5](https://github.com/goatherdai/yaah/compare/v0.195.4...v0.195.5) (2026-11-19)


### Bug Fixes

* **tools:** harden typed-nil service and pin role filter contract ([9ba47eb](https://github.com/goatherdai/yaah/commit/9ba47eba3f3f1e4f3dea6f2eff6ee24f64f20785))


### Code Refactoring

* **tools:** break the reverse import into the agent family ([e06b848](https://github.com/goatherdai/yaah/commit/e06b84820766ad4ccd5ab76c39101055c2b4e7a9))

## [0.195.4](https://github.com/goatherdai/yaah/compare/v0.195.3...v0.195.4) (2026-11-19)


### Bug Fixes

* **workflow:** an oversized prompt interpolation is a refusal, not a preview ([a1fd799](https://github.com/goatherdai/yaah/commit/a1fd79906c1801ed9aef2ee4b58d3b9f023e27de))
* **workflow:** the door's prompt render carries the report budget ([6ece59f](https://github.com/goatherdai/yaah/commit/6ece59fec46c6a4e1124304adb236950cc5e3330))

## [0.195.3](https://github.com/goatherdai/yaah/compare/v0.195.2...v0.195.3) (2026-11-19)


### Bug Fixes

* **workflow:** emit renders the full report; gate pins the report-lane gap ([0f6fd77](https://github.com/goatherdai/yaah/commit/0f6fd7770fbbc4890ee7caffdb28eba52860977b))

## [0.195.2](https://github.com/goatherdai/yaah/compare/v0.195.1...v0.195.2) (2026-11-19)


### Bug Fixes

* **agent:** preserve no-registry behavior for typed-nil ports ([54c66b4](https://github.com/goatherdai/yaah/commit/54c66b46e433b5f1ea2998cd7fcd77e6ad7101ba))


### Code Refactoring

* **agent:** make the tool registry a consumer-side port ([2bc33b0](https://github.com/goatherdai/yaah/commit/2bc33b0b7a3a652277e40faa5e61e3e7118a4d03))
* **agent:** make the tool registry a consumer-side port ([48b51f2](https://github.com/goatherdai/yaah/commit/48b51f2fb5d1e4874b41582e90125229b78f88f4))

## [0.195.1](https://github.com/goatherdai/yaah/compare/v0.195.0...v0.195.1) (2026-11-19)


### Code Refactoring

* **workflow:** assert node payload matches its kind at resolve time ([68e5233](https://github.com/goatherdai/yaah/commit/68e52330f5759ecf225dd212405f6dde62ac1736))
* **workflow:** assert node payload matches its kind at resolve time ([f65cbbc](https://github.com/goatherdai/yaah/commit/f65cbbcc4ecf630b2cf1bdad20ae2451fc4f9cda))


### Tests

* **cmd:** architecture-review example drives a restricted end-to-end run ([e09fdb9](https://github.com/goatherdai/yaah/commit/e09fdb914d2fb977d207a7d278b37f8b44615be0))
* **cmd:** architecture-review example end-to-end restriction run ([c32f81e](https://github.com/goatherdai/yaah/commit/c32f81e5b6b3399306b353aab0ec356792a22961))
* **cmd:** pin the example's unenforced report-lane posture by name ([5b2fc51](https://github.com/goatherdai/yaah/commit/5b2fc510ecb27e3b811a9ecd21e025bfb413d8e6))

## [0.195.0](https://github.com/goatherdai/yaah/compare/v0.194.0...v0.195.0) (2026-11-19)


### Features

* **workflow:** architecture-review example with aspect fan-out and settle ([69afb56](https://github.com/goatherdai/yaah/commit/69afb56b6991676ccb7646a21df0de0db54c5085))
* **workflow:** architecture-review example with aspect fan-out and settle ([5b4d524](https://github.com/goatherdai/yaah/commit/5b4d524102a5a455017aa92e14bf2bec13fde269))


### Bug Fixes

* **host:** refuse a dispatch whose isolation posture cannot be enforced ([c807b76](https://github.com/goatherdai/yaah/commit/c807b76091bc7681fb9b44fb154f2b7dfb6a3527))
* **workflow:** address review findings on the architecture-review example ([6349fd8](https://github.com/goatherdai/yaah/commit/6349fd818e14c58c3d1cdc6a368f33c9b87b2de0))


### Code Refactoring

* **workflow:** record call child outcome as structured fields ([1c565bc](https://github.com/goatherdai/yaah/commit/1c565bcc0a864f84d9b6b9a92bb35fc22db1b721))
* **workflow:** record call child outcome as structured fields ([25ae70d](https://github.com/goatherdai/yaah/commit/25ae70d70a8759ffa6c5da80e8c67376eebc94d3))
* **workflow:** share the intrinsic validation family chain ([c4e17b0](https://github.com/goatherdai/yaah/commit/c4e17b03d5dcc3634b802a905603bcf1b1ac28ff))


### Documentation

* **workflow:** five bench tasks and docs/workflows.md (yaah-0u0v.27) ([#1681](https://github.com/goatherdai/yaah/issues/1681)) ([4977634](https://github.com/goatherdai/yaah/commit/497763488d460eab28c72acfd4dbf1d927500457))


### Tests

* **workflow:** close the two enum-parity drift gaps from review ([0c43622](https://github.com/goatherdai/yaah/commit/0c43622dd3bb3be9b68e0c55247b7e9b2cbcb0ec))
* **workflow:** cover the store adapter and trace vocabulary ([266594d](https://github.com/goatherdai/yaah/commit/266594dadc3932b6d0c0cbcace6e3a53ed40e20d))
* **workflow:** guard spec/ir enum drift with registry parity tests ([666635d](https://github.com/goatherdai/yaah/commit/666635d054f7314ee9f9265b9ad8e8990374ef3c))
* **workflow:** guard spec/ir enum drift with registry parity tests ([a9a2d40](https://github.com/goatherdai/yaah/commit/a9a2d40ce7646a5e83430970933ec1b2abf1c3fb))
* **workflow:** harden checkpoint persistence and share validation seam ([cf97fe2](https://github.com/goatherdai/yaah/commit/cf97fe2bfa9fa5bee4b6980c0ff63e81410bd1f7))

## [0.194.0](https://github.com/buchenberg/yaah/compare/v0.193.0...v0.194.0) (2026-11-18)


### Features

* **workflow:** adversarial security suite for untrusted specs (yaah-0u0v.26) ([#1679](https://github.com/buchenberg/yaah/issues/1679)) ([4ec3dd7](https://github.com/buchenberg/yaah/commit/4ec3dd7467613ddcb898bd596a7085ca2c54fc23))

## [0.193.0](https://github.com/buchenberg/yaah/compare/v0.192.0...v0.193.0) (2026-11-18)


### Features

* **tools:** require an explicit overwrite, stash the old bytes, accept if_digest ([#1675](https://github.com/buchenberg/yaah/issues/1675)) ([b6c68f4](https://github.com/buchenberg/yaah/commit/b6c68f48c9baad4cde993d53be8d62c96d53f102))
* **workflow:** replay mode and resume idempotency hardening (yaah-0u0v.25) ([#1676](https://github.com/buchenberg/yaah/issues/1676)) ([d82b290](https://github.com/buchenberg/yaah/commit/d82b290e040a4bc557285269ae0ce037ab01676e))

## [0.192.0](https://github.com/buchenberg/yaah/compare/v0.191.1...v0.192.0) (2026-11-18)


### Features

* **workflow:** workflow-level on_abort dispositions (yaah-0u0v.24) ([#1672](https://github.com/buchenberg/yaah/issues/1672)) ([c1bb6ce](https://github.com/buchenberg/yaah/commit/c1bb6ce5cc30d81c08dbc1ec500d367a30577223))


### Bug Fixes

* **tools:** retry a Windows atomic replace while another handle holds the target ([#1673](https://github.com/buchenberg/yaah/issues/1673)) ([8984994](https://github.com/buchenberg/yaah/commit/898499462842b3bea44475fafb9a6e07815e6b44))

## [0.191.1](https://github.com/buchenberg/yaah/compare/v0.191.0...v0.191.1) (2026-11-18)


### Bug Fixes

* **agent:** bound degenerate model output and close sessions on exit ([#1668](https://github.com/buchenberg/yaah/issues/1668)) ([1feb57d](https://github.com/buchenberg/yaah/commit/1feb57d39ea96889c6443a94af90abc6c1d5eb11))

## [0.191.0](https://github.com/buchenberg/yaah/compare/v0.190.0...v0.191.0) (2026-11-18)


### Features

* **workflow:** call subworkflows with registry and depth limits (yaah-0u0v.23) ([#1669](https://github.com/buchenberg/yaah/issues/1669)) ([27b7617](https://github.com/buchenberg/yaah/commit/27b76179596a0be58bb5501b4f05935561f9ea59))

## [0.190.0](https://github.com/buchenberg/yaah/compare/v0.189.0...v0.190.0) (2026-11-17)


### Features

* **workflow:** per-item fan-out diagrams, standalone proposal lane, prose-tolerant structured outputs ([#1666](https://github.com/buchenberg/yaah/issues/1666)) ([c99ed1b](https://github.com/buchenberg/yaah/commit/c99ed1b268d922f108488cd084066bfb516ee69d))

## [0.189.0](https://github.com/buchenberg/yaah/compare/v0.188.1...v0.189.0) (2026-11-16)


### Features

* **workflow:** standalone workflow run + readable explain mermaid ([#1664](https://github.com/buchenberg/yaah/issues/1664)) ([b927acd](https://github.com/buchenberg/yaah/commit/b927acdace95b4ab6bb35ee93680a50789b37a45))

## [0.188.1](https://github.com/buchenberg/yaah/compare/v0.188.0...v0.188.1) (2026-11-14)


### Documentation

* **workflow:** track the workflow DSL design plan in-repo ([#1662](https://github.com/buchenberg/yaah/issues/1662)) ([0a799a0](https://github.com/buchenberg/yaah/commit/0a799a0c18854526f35c447fff3ac6551f4afe4b))

## [0.188.0](https://github.com/buchenberg/yaah/compare/v0.187.0...v0.188.0) (2026-11-14)


### Features

* **workflow:** gate node with deterministic assert and judge (yaah-0u0v.21) ([#1660](https://github.com/buchenberg/yaah/issues/1660)) ([bfd8441](https://github.com/buchenberg/yaah/commit/bfd8441cd41aa591fec895f2929c76fff63f102f))

## [0.187.0](https://github.com/buchenberg/yaah/compare/v0.186.0...v0.187.0) (2026-11-14)


### Features

* **workflow:** join any and quorum with cooperative cancellation (yaah-0u0v.19) ([#1658](https://github.com/buchenberg/yaah/issues/1658)) ([b2e57f1](https://github.com/buchenberg/yaah/commit/b2e57f177b9a9f69d790c1d244e7514196b8a54b))
* **workflow:** select node with judge, first_success, and smallest_diff (yaah-0u0v.20) ([#1659](https://github.com/buchenberg/yaah/issues/1659)) ([65f5008](https://github.com/buchenberg/yaah/commit/65f500854bcd1f25f391a88e7458ac1b2972bf46))
* **workflow:** workflow trace records and explain --from-trace (yaah-0u0v.17) ([#1655](https://github.com/buchenberg/yaah/issues/1655)) ([c6cece4](https://github.com/buchenberg/yaah/commit/c6cece447416bae051a3f4a9a67c0283062aac99))

## [0.186.0](https://github.com/buchenberg/yaah/compare/v0.185.0...v0.186.0) (2026-11-14)


### Features

* **workflow:** durable workflow state and crash-safe resume (yaah-0u0v.16) ([#1653](https://github.com/buchenberg/yaah/issues/1653)) ([f4986f4](https://github.com/buchenberg/yaah/commit/f4986f483e154e794bbcdf672b7a894fab7acfbc))

## [0.185.0](https://github.com/buchenberg/yaah/compare/v0.184.1...v0.185.0) (2026-11-14)


### Features

* **workflow:** fanout with join all and per-item failure (yaah-0u0v.14) ([#1650](https://github.com/buchenberg/yaah/issues/1650)) ([e0c38b6](https://github.com/buchenberg/yaah/commit/e0c38b6e5d9c1b1dcbe5256018a289daad001f09))
* **workflow:** loop, branch, and aggregate nodes (yaah-0u0v.15) ([#1652](https://github.com/buchenberg/yaah/issues/1652)) ([b500c74](https://github.com/buchenberg/yaah/commit/b500c744b359cb6e5834eca6dd5e6e26bbb2ad28))

## [0.184.1](https://github.com/buchenberg/yaah/compare/v0.184.0...v0.184.1) (2026-11-14)


### Bug Fixes

* **agent:** rename duplicate tool_use ids on arrival so tool turns can't brick a session (yaah-yfxg) ([#1648](https://github.com/buchenberg/yaah/issues/1648)) ([02970a2](https://github.com/buchenberg/yaah/commit/02970a2d25fb08180fe2061523d3f300bdcacb1b))

## [0.184.0](https://github.com/buchenberg/yaah/compare/v0.183.0...v0.184.0) (2026-11-14)


### Features

* **workflow:** proposal and settle nodes over the retained lane (yaah-0u0v.13) ([#1646](https://github.com/buchenberg/yaah/issues/1646)) ([75ee8bf](https://github.com/buchenberg/yaah/commit/75ee8bf49a0aaef20da3a9e516c1238bdc7c9e74))

## [0.183.0](https://github.com/buchenberg/yaah/compare/v0.182.0...v0.183.0) (2026-11-14)


### Features

* **workflow:** runtime workflow execution + 'yaah workflow run' CLI (yaah-0u0v.12) ([#1644](https://github.com/buchenberg/yaah/issues/1644)) ([436a1da](https://github.com/buchenberg/yaah/commit/436a1da8816a31f669e84f4dda4856c5d4d07e33))

## [0.182.0](https://github.com/buchenberg/yaah/compare/v0.181.0...v0.182.0) (2026-11-14)


### Features

* **workflow:** deterministic scheduler core (yaah-0u0v.11) ([ef833bd](https://github.com/buchenberg/yaah/commit/ef833bd4e0776230a082a2959349178f0e3f323c))


### Bug Fixes

* **workflow:** scheduler review round — honest teardown, tidy log lines (yaah-0u0v.11) ([cf6ec89](https://github.com/buchenberg/yaah/commit/cf6ec8972edff6b91bbe88045056b187ea14326b))
* **workflow:** scheduler review round 2 — Cancel drops ctx, merged stop doc, status orDash (yaah-0u0v.11) ([e7abe7b](https://github.com/buchenberg/yaah/commit/e7abe7b45a9eb018d8b634536844099c3bba8653))

## [0.181.0](https://github.com/buchenberg/yaah/compare/v0.180.0...v0.181.0) (2026-11-14)


### Features

* **workflow:** validate and explain CLI skeleton (yaah-0u0v.9) ([a867597](https://github.com/buchenberg/yaah/commit/a867597e80d7d9538a7cba969fe3bd795ddc4405))
* **workflow:** validate and explain CLI skeleton (yaah-0u0v.9) ([fc664ce](https://github.com/buchenberg/yaah/commit/fc664ceb85fd16728256f14cd59e8bfb6a32bb92))


### Bug Fixes

* **workflow:** honor the documented report contracts (review [#1640](https://github.com/buchenberg/yaah/issues/1640)) ([958c410](https://github.com/buchenberg/yaah/commit/958c41033edd69ad870135b35157fd0bac5bc704))
* **workflow:** review round 2 — escape mermaid, honest findings line, proof-aligned producers ([63aee9f](https://github.com/buchenberg/yaah/commit/63aee9ff2d21de3e298892ac0afea371ad6db880))

## [0.180.0](https://github.com/buchenberg/yaah/compare/v0.179.1...v0.180.0) (2026-11-13)


### Features

* **workflow:** proposal linearity and settlement validation WF020-WF029 (yaah-0u0v.7) ([ee4d657](https://github.com/buchenberg/yaah/commit/ee4d657b20aede02323e9375997b62a1cccd6dd5))
* **workflow:** proposal linearity and settlement validation WF020-WF029 (yaah-0u0v.7) ([7e6bc5d](https://github.com/buchenberg/yaah/commit/7e6bc5deb9153b7956a111baece7e984f16891d1))

## [0.179.1](https://github.com/buchenberg/yaah/compare/v0.179.0...v0.179.1) (2026-11-13)


### Bug Fixes

* **ir:** resolve-time fidelity for settle policy, selector field, and loop index (yaah-0u0v.31/.32/.33) ([972617b](https://github.com/buchenberg/yaah/commit/972617b2e25adfc26ebf29c24ef2c39cf6729336))


### Documentation

* **ir:** pin the no-op selector field semantics as a retention filter (review) ([f4ca04d](https://github.com/buchenberg/yaah/commit/f4ca04df4a8de60554327ca0d1dc400484bfa9af))

## [0.179.0](https://github.com/buchenberg/yaah/compare/v0.178.0...v0.179.0) (2026-11-13)


### Features

* **workflow:** authority and cost validation WF030-WF036 (yaah-0u0v.8) ([5b2ec3b](https://github.com/buchenberg/yaah/commit/5b2ec3bf550ab07ccd1d128f31a9867368084c23))
* **workflow:** value and template validation WF010-WF014 (yaah-0u0v.6) ([3516e01](https://github.com/buchenberg/yaah/commit/3516e0128e18129789f81a944335e555956a9b26))
* **workflow:** value/template WF010-WF014 + authority/cost WF030-WF036 validation (yaah-0u0v.6, yaah-0u0v.8) ([4891675](https://github.com/buchenberg/yaah/commit/489167513695cfeddb42769801d1b2c9e99ba3a6))


### Bug Fixes

* **workflow:** attribute an exceeded host ceiling correctly in WF033 (review) ([5626063](https://github.com/buchenberg/yaah/commit/5626063f51384472dc0cbcadd19eea160ec25fdd))
* **workflow:** do not re-price a negative budget against the host ceiling (review) ([427507e](https://github.com/buchenberg/yaah/commit/427507e219aaa2a20c164e83ae0724e224be29fb))


### Tests

* **workflow:** pin the two-finding WF033 host-ceiling attribution shape ([1f8b6fa](https://github.com/buchenberg/yaah/commit/1f8b6fa277682b1bbfeda154439712d419a2e495))

## [0.178.0](https://github.com/buchenberg/yaah/compare/v0.177.1...v0.178.0) (2026-11-13)


### Features

* **workflow:** structural validation WF001-WF005 (yaah-0u0v.5) ([d5f1740](https://github.com/buchenberg/yaah/commit/d5f174016efd6e12bd45ee9153acc43e2c23eeee))
* **workflow:** structural validation WF001-WF005 + bench IR mapping (yaah-0u0v.5, yaah-0u0v.10) ([c84021f](https://github.com/buchenberg/yaah/commit/c84021fe22effd63d305a31a82ba854374b56afc))


### Bug Fixes

* **workflow:** WF004 join-all reachability semantics + review doc clarifications (yaah-0u0v.5) ([2038bf3](https://github.com/buchenberg/yaah/commit/2038bf327b4db47a291647135b8c81f219394dc7))


### Documentation

* **workflow:** bench IR mapping and bounded-repair golden (yaah-0u0v.10) ([0fb3beb](https://github.com/buchenberg/yaah/commit/0fb3beb297ba61e44dfb030eb687d0dee3bf24ae))

## [0.177.1](https://github.com/buchenberg/yaah/compare/v0.177.0...v0.177.1) (2026-11-13)


### Bug Fixes

* **agent:** line-align truncation cuts and make single-line spills pageable ([da41197](https://github.com/buchenberg/yaah/commit/da411971da72377a4f058ec1e7e9cda5aae0b808))
* **agent:** line-align truncation cuts and make single-line spills pageable (yaah-was9.13, yaah-was9.14) ([1e7b0b0](https://github.com/buchenberg/yaah/commit/1e7b0b01e84a1e4eede3006db77092e0457c1a61))

## [0.177.0](https://github.com/buchenberg/yaah/compare/v0.176.1...v0.177.0) (2026-11-13)


### Features

* **pubsub:** per-subscriber stats; settle teardown ownership ([1b3896f](https://github.com/buchenberg/yaah/commit/1b3896fc26f95df5061490ce480c69d0a34a8d48))
* **pubsub:** per-subscriber stats; settle teardown ownership (yaah-8jou.5, yaah-8jou.7) ([b0b1c7b](https://github.com/buchenberg/yaah/commit/b0b1c7baf35756aeb25ac0dd6f94d492ab3de088))


### Bug Fixes

* **events:** keep the loop-package exclusion slash-form on Windows ([d7fd7ee](https://github.com/buchenberg/yaah/commit/d7fd7ee853618628d510b0b807f654f8e673fa24))


### Documentation

* **pubsub:** address review — Stats quiescence caveat, honest retire wording, flake-proof test budget ([5342f66](https://github.com/buchenberg/yaah/commit/5342f667c5926b7cdb6298910e01002a686eb140))


### Tests

* **events:** AST-based exhaustive gate + document the no-mutation contract ([211cedc](https://github.com/buchenberg/yaah/commit/211cedca10e6fd9283c3e59201e9f4cd9d7c8011))

## [0.176.1](https://github.com/buchenberg/yaah/compare/v0.176.0...v0.176.1) (2026-11-13)


### Bug Fixes

* **agent:** must-deliver classification for critical events + wire CtxMgr.Broker ([1e9d256](https://github.com/buchenberg/yaah/commit/1e9d256e47164ee5580f8821b9d1730ce7d32992))

## [0.176.0](https://github.com/buchenberg/yaah/compare/v0.175.10...v0.176.0) (2026-11-13)


### Features

* **pubsub:** cancel-handle subscriptions and one shared MustDeliver deadline ([5725c15](https://github.com/buchenberg/yaah/commit/5725c155eb3ee463b0b90f256480aa68ed4a9da4))
* **pubsub:** cancel-handle subscriptions and one shared MustDeliver deadline (yaah-8jou.3, yaah-8jou.4) ([5b5ea08](https://github.com/buchenberg/yaah/commit/5b5ea08dd2c61570a8a368f2d4f14c057a69f5e2))


### Code Refactoring

* **pubsub:** address review — use the view's cancel handle in Close, explicit expired flag ([83ff94f](https://github.com/buchenberg/yaah/commit/83ff94fe7126896ae7cd11513fe143b8f1bc88b4))

## [0.175.10](https://github.com/buchenberg/yaah/compare/v0.175.9...v0.175.10) (2026-11-13)


### Documentation

* correct stale containment backend lists and SECURITY.md approval semantics ([aa8a010](https://github.com/buchenberg/yaah/commit/aa8a010d2be6760089ac1181796a060eb843be9a))

## [0.175.9](https://github.com/buchenberg/yaah/compare/v0.175.8...v0.175.9) (2026-11-13)


### Documentation

* **orch:** cite the belt measurements instead of restating them ([926011a](https://github.com/buchenberg/yaah/commit/926011a4d8a1fd7d511b1d68deb6ab344c23ecf1))

## [0.175.8](https://github.com/buchenberg/yaah/compare/v0.175.7...v0.175.8) (2026-11-13)


### Bug Fixes

* **dispatch:** pre-write content guard refuses apply over parent edits (yaah-gkll.2) ([02c8390](https://github.com/buchenberg/yaah/commit/02c8390630e02a199da794ae71d4852528e641a2))
* **dispatch:** pre-write content guard refuses apply over parent edits (yaah-gkll.2) ([12d59e7](https://github.com/buchenberg/yaah/commit/12d59e77e6a68388b61baee79a3982e7b463b87f))

## [0.175.7](https://github.com/buchenberg/yaah/compare/v0.175.6...v0.175.7) (2026-11-13)


### Documentation

* **orch:** record the nine-task board's first full-suite run (yaah-4pmm) ([9ca954c](https://github.com/buchenberg/yaah/commit/9ca954c5bf597ba204d198109e7e98130d6fa5d3))
* **orch:** record the nine-task board's first full-suite run (yaah-4pmm) ([7348c54](https://github.com/buchenberg/yaah/commit/7348c546517128f834004a01511ff387bc7e3f6d))

## [0.175.6](https://github.com/buchenberg/yaah/compare/v0.175.5...v0.175.6) (2026-11-13)


### Bug Fixes

* **compaction:** fallback trim resolves its trigger, records, and preserves the task (yaah-l12q) ([04b23c7](https://github.com/buchenberg/yaah/commit/04b23c702c941ac1f486be30054f6e4ca8d46307))

## [0.175.5](https://github.com/buchenberg/yaah/compare/v0.175.4...v0.175.5) (2026-11-13)


### Bug Fixes

* **compaction:** honour the reasoning-protection window so history can be dropped (yaah-6a6c) ([dba46d7](https://github.com/buchenberg/yaah/commit/dba46d7383955154096fe07b4b937d3965303d5b))
* **compaction:** honour the reasoning-protection window so history can be dropped (yaah-6a6c) ([50eb917](https://github.com/buchenberg/yaah/commit/50eb91708d7cd036ff055b9d6ee32400a07fea66))

## [0.175.4](https://github.com/buchenberg/yaah/compare/v0.175.3...v0.175.4) (2026-11-12)


### Bug Fixes

* **resume:** hydrate the anchored summary and stop duplicating it (yaah-an55) ([c7e0c3a](https://github.com/buchenberg/yaah/commit/c7e0c3aacb25f597cee716ba99beb13cdd521773))
* **resume:** hydrate the anchored summary and stop duplicating it (yaah-an55) ([7599696](https://github.com/buchenberg/yaah/commit/7599696f36609a562fc33c05210ddbd456f18962))

## [0.175.3](https://github.com/buchenberg/yaah/compare/v0.175.2...v0.175.3) (2026-11-12)


### Bug Fixes

* **compaction:** persist the fallback's summary record (yaah-l12q) ([e588701](https://github.com/buchenberg/yaah/commit/e588701ca24345692c0980db7291662f11106e88))
* **compaction:** record the trim marker only when trim dropped messages (yaah-l12q) ([f8a0cc9](https://github.com/buchenberg/yaah/commit/f8a0cc9efb705141a15e8586ae8ff62e4f9d73f7))

## [0.175.2](https://github.com/buchenberg/yaah/compare/v0.175.1...v0.175.2) (2026-11-12)


### Bug Fixes

* **reaper:** spare resumed scopes that carry a re-adopted substrate (yaah-dbik) ([5eec20a](https://github.com/buchenberg/yaah/commit/5eec20a5716d6a1363b602ebd6d2a4d9c6102ba9))


### Documentation

* **design:** resolve the lazy toolbelt review questions (yaah-6mi9.4) ([6ce0734](https://github.com/buchenberg/yaah/commit/6ce0734e757dafbc5cd0af38ea0f09be7b011240))
* **design:** resolve the lazy toolbelt review questions (yaah-6mi9.4) ([aa1767b](https://github.com/buchenberg/yaah/commit/aa1767b965ec43cd96c593fe1d3afd9de476ab4b))

## [0.175.1](https://github.com/buchenberg/yaah/compare/v0.175.0...v0.175.1) (2026-11-12)


### Documentation

* **design:** the lazy toolbelt — conformance matrix first (yaah-6mi9.4) ([e593f7b](https://github.com/buchenberg/yaah/commit/e593f7bf7cd19bfaf30301bde275c647431240fa))
* **design:** the lazy toolbelt — conformance matrix first (yaah-6mi9.4) ([85c534d](https://github.com/buchenberg/yaah/commit/85c534d7c85fc96f3125794540dcdf43a57d07ad))

## [0.175.0](https://github.com/buchenberg/yaah/compare/v0.174.0...v0.175.0) (2026-11-12)


### Features

* **wake:** gate wait_for and watch to interactive sessions (yaah-6mi9.2) ([485e5e1](https://github.com/buchenberg/yaah/commit/485e5e19aaaed954150a72b315cdb5d73976bb62))
* **wake:** gate wait_for and watch to interactive sessions (yaah-6mi9.2) ([b20afd3](https://github.com/buchenberg/yaah/commit/b20afd3059d37cc480ebc896bd76f351449cbc7a))


### Bug Fixes

* **belt:** local sessions belt-know apply_out (yaah-6mi9.2 smoke) ([066fad4](https://github.com/buchenberg/yaah/commit/066fad4c9009006471540f5fffdc8fa5bccff413))
* **roles:** make counter and checker work in bash-denied sandboxes ([df7f737](https://github.com/buchenberg/yaah/commit/df7f7372136f74eb8326be18386a6af946c210c0))
* **roles:** make counter and checker work in bash-denied sandboxes ([ecb6210](https://github.com/buchenberg/yaah/commit/ecb6210e08b1c232d5f26b116e2d2ea2e9590c3a))

## [0.174.0](https://github.com/buchenberg/yaah/compare/v0.173.1...v0.174.0) (2026-11-12)


### Features

* **belt:** curated default orchestrator belt (yaah-6mi9.1) ([7b21e32](https://github.com/buchenberg/yaah/commit/7b21e323c07473f6d78208c95e6adaf9f83e3122))
* **belt:** curated default orchestrator belt (yaah-6mi9.1) ([5674f17](https://github.com/buchenberg/yaah/commit/5674f17a182eb58e983b8f179b8f51a1fab3e261))


### Bug Fixes

* **belt:** Admit knows the trimmed name it allowed (yaah-6mi9.1 review) ([38679de](https://github.com/buchenberg/yaah/commit/38679deb5b1808d3fbcaaf4f4dd06dff745a8f72))
* **belt:** Admit marks names known; split the persona warning by cause (yaah-6mi9.1 review, round 2) ([9739b9d](https://github.com/buchenberg/yaah/commit/9739b9dd239b97865fbe6a6af56e50598427e858))
* **belt:** admit the gated feature lanes and MCP; pin the registry boundary (yaah-6mi9.1 review) ([1efc34d](https://github.com/buchenberg/yaah/commit/1efc34de61ad299e34e22ba8584d276489833d88))

## [0.173.1](https://github.com/buchenberg/yaah/compare/v0.173.0...v0.173.1) (2026-11-12)


### Bug Fixes

* **llm:** fail fast on un-authenticatable requests; one credential predicate ([fe06f8d](https://github.com/buchenberg/yaah/commit/fe06f8dec4dd577e152249fc379a42720d8eb478))
* **llm:** fail fast on un-authenticatable requests; one credential predicate ([77f9a27](https://github.com/buchenberg/yaah/commit/77f9a2717cf0d8313a65e78cfd161f3bd5303636))

## [0.173.0](https://github.com/buchenberg/yaah/compare/v0.172.0...v0.173.0) (2026-11-12)


### Features

* **permissions:** saved-allow secrets carve-out, rolefile schema, config hot reload ([699172c](https://github.com/buchenberg/yaah/commit/699172c3e1bf50a87d364d4cf1fcde35eb289d81))
* **permissions:** saved-allow secrets carve-out, rolefile schema, permission hot reload ([d0fe694](https://github.com/buchenberg/yaah/commit/d0fe694659e921d836229d547e97525de359b649))


### Bug Fixes

* **config:** keep last-known permission rules when config.yaml vanishes ([fa27da8](https://github.com/buchenberg/yaah/commit/fa27da876430e4781d3306c48b6e2b9f102a766d))
* **permissions:** decide the saved-allow carve-out on the call, not the row ([39e6ed6](https://github.com/buchenberg/yaah/commit/39e6ed6c0428f4682a8bff7007489c13759a6eca))


### Documentation

* cover saved-allow carve-out, rolefile schema, permission hot reload ([3b24dcd](https://github.com/buchenberg/yaah/commit/3b24dcd77fa11cd27030e578c6ce3c03570d13c2))
* **rolefile:** accept empty enum values; correct the carve-out and reload docs ([fdb87e6](https://github.com/buchenberg/yaah/commit/fdb87e6fb77a48af968aadb4b99c4698b98e3c6a))

## [0.172.0](https://github.com/buchenberg/yaah/compare/v0.171.1...v0.172.0) (2026-11-12)


### Features

* **tools:** write receipts make a lost update visible (yaah-qlli) ([2f4e8bf](https://github.com/buchenberg/yaah/commit/2f4e8bfebb55ce29274f008f0e86573ed6e61a35))


### Bug Fixes

* **tools:** relate a receipt path to its root through any alias (yaah-qlli) ([4afbc89](https://github.com/buchenberg/yaah/commit/4afbc8902d139330cb0b725b7ba812ffe3154693))
* **tools:** serialize same-path writes and refuse stale ones (yaah-qlli) ([fe28cec](https://github.com/buchenberg/yaah/commit/fe28cec076e6f7a5a6e1012a97a333054a639568))
* **tools:** serialize same-path writes, refuse stale ones, report receipts (yaah-qlli) ([f536187](https://github.com/buchenberg/yaah/commit/f5361877ef9f4e8b8d6f7a4bc7ed33ca6102b239))


### Documentation

* **tools:** scope the append guarantee to append-vs-append (yaah-qlli) ([f47c87c](https://github.com/buchenberg/yaah/commit/f47c87c0c86ab531ec7ca1dce2a78055489d4ece))


### Tests

* **tools:** make the file-write guard tests platform-correct (yaah-qlli) ([64323ad](https://github.com/buchenberg/yaah/commit/64323ada7bf473935be46c51fa7d74e6dcec51c4))
* **tools:** pin the aliased-root relation against real paths (yaah-qlli) ([37a1b30](https://github.com/buchenberg/yaah/commit/37a1b30e73a736f7f6301d06f9f696a0d8b55422))

## [0.171.1](https://github.com/buchenberg/yaah/compare/v0.171.0...v0.171.1) (2026-11-12)


### Bug Fixes

* **personas:** address review — construction belt note, frame hardening, rune-safe truncation ([70130e5](https://github.com/buchenberg/yaah/commit/70130e5c5c0999b5ca44e6da567f3159f9ef7b5b))
* **personas:** security hardening follow-ups from the agent-files epic (yaah-21uk.17) ([d9b2c16](https://github.com/buchenberg/yaah/commit/d9b2c1608e2a055d8fa78c3aef92aa60203e0787))
* **personas:** security hardening follow-ups from the agent-files epic (yaah-21uk.17) ([daa04c9](https://github.com/buchenberg/yaah/commit/daa04c94a0607842f908997db84a7729abf2b1fd))
* **personas:** strip pre-frame body layer, rebind belt note on bail-outs ([847dbc7](https://github.com/buchenberg/yaah/commit/847dbc7731cc55720ef73f715e892de365810d79))

## [0.171.0](https://github.com/buchenberg/yaah/compare/v0.170.0...v0.171.0) (2026-11-12)


### Features

* **dispatch:** universal typed result envelope for delegate lanes (yaah-was9.1) ([65d8768](https://github.com/buchenberg/yaah/commit/65d87686e9d1aaf4ac295236c9ff6e1ebacf0c0f))

## [0.170.0](https://github.com/buchenberg/yaah/compare/v0.169.0...v0.170.0) (2026-11-12)


### Features

* **workflow:** resolved IR, structured selectors, and template binding (yaah-0u0v.4) ([ed53833](https://github.com/buchenberg/yaah/commit/ed53833dd738eb30ea1a701092f187130fd452f5))
* **workflow:** resolved IR, structured selectors, and template binding (yaah-0u0v.4) ([6b78dd0](https://github.com/buchenberg/yaah/commit/6b78dd0ffe7f92044d7519d42f5c2a99c90d0533))

## [0.169.0](https://github.com/buchenberg/yaah/compare/v0.168.0...v0.169.0) (2026-11-12)


### Features

* **workflow:** spec types, JSON schema, strict decoder, and canonical hash (yaah-0u0v.3) ([25d9455](https://github.com/buchenberg/yaah/commit/25d945599f670a0fdba8525ffcf7c3e866f0f59b))
* **workflow:** spec types, JSON schema, strict decoder, and canonical hash (yaah-0u0v.3) ([80a98b2](https://github.com/buchenberg/yaah/commit/80a98b280cf38060574700c7e19eea0bb4f74a71))

## [0.168.0](https://github.com/buchenberg/yaah/compare/v0.167.1...v0.168.0) (2026-11-12)


### Features

* **acp:** persist allow-always decisions project-scoped (yaah-x6vi.6) ([3fe9bc7](https://github.com/buchenberg/yaah/commit/3fe9bc700a9938a241016c16caa3b2988c8adf28))
* **acp:** persist allow-always decisions to the saved-approval store (yaah-x6vi.6, write half) ([7fa207c](https://github.com/buchenberg/yaah/commit/7fa207c5bf34a54b933263812174d03aea05eeaf))
* **acp:** wire the saved-approval store into ACP serve (yaah-x6vi.6) ([36afca7](https://github.com/buchenberg/yaah/commit/36afca75a3727150c3589006e00252ca50a18156))

## [0.167.1](https://github.com/buchenberg/yaah/compare/v0.167.0...v0.167.1) (2026-11-12)


### Bug Fixes

* **tools:** drop unused retainedRunError alias ([f35f916](https://github.com/buchenberg/yaah/commit/f35f916b41a19a7c088422b93c66ccfececf7794))


### Code Refactoring

* **dispatch:** extract typed Run and Settle core ([391b9cb](https://github.com/buchenberg/yaah/commit/391b9cbafeccd3ed28fdb2ba6ff649301bf939d7))
* **dispatch:** extract typed Run and Settle core (yaah-0u0v.2) ([e981534](https://github.com/buchenberg/yaah/commit/e981534f65f89c18480378149e11f5d7ccf35b8d))

## [0.167.0](https://github.com/buchenberg/yaah/compare/v0.166.4...v0.167.0) (2026-11-12)


### Features

* **permissions:** durable project-scoped saved approvals (yaah-x6vi.6) ([f2abe27](https://github.com/buchenberg/yaah/commit/f2abe275ff1d5e6df289575b16cd79855536dc91))


### Bug Fixes

* **permissions:** drop unused saved-permission DDL const (staticcheck U1000) ([db5aa88](https://github.com/buchenberg/yaah/commit/db5aa88ec5c4fd0bc2da2ceb46eaa70a15eeddd3))
* **permissions:** review fixes for saved approvals — canonical read key, surfaced store errors, no partial reads ([5decd0a](https://github.com/buchenberg/yaah/commit/5decd0ab96995ed49f694d540db8aa71b69a36f5))

## [0.166.4](https://github.com/buchenberg/yaah/compare/v0.166.3...v0.166.4) (2026-11-12)


### Code Refactoring

* **permissions:** fold approval/mcp_approval posture into the single Authorize evaluator ([b0f4b35](https://github.com/buchenberg/yaah/commit/b0f4b35d6792dd219828f8cdf47bb425413d15f5))

## [0.166.3](https://github.com/buchenberg/yaah/compare/v0.166.2...v0.166.3) (2026-11-12)


### Bug Fixes

* **permissions:** name the matched resource in ruleset deny refusals ([e87c97a](https://github.com/buchenberg/yaah/commit/e87c97a93d21dd96a8cf796ae2464cd027358a88))


### Code Refactoring

* **permissions:** single Authorize() entry point (bead yaah-x6vi.4) ([614ff48](https://github.com/buchenberg/yaah/commit/614ff484e28f227315aebd1a685525d0187b16ca))
* **permissions:** single Authorize() entry point + decision-matrix conformance test ([1bcf36c](https://github.com/buchenberg/yaah/commit/1bcf36c2ee043029e29211d2dcd8cef16af9cb2a))

## [0.166.2](https://github.com/buchenberg/yaah/compare/v0.166.1...v0.166.2) (2026-11-12)


### Code Refactoring

* **permissions:** address approval-posture review comments ([27a3933](https://github.com/buchenberg/yaah/commit/27a39339a3bf6047331341ddba95c070a2e82b20))
* **permissions:** derive the approval posture into one value object ([afcc344](https://github.com/buchenberg/yaah/commit/afcc3440a51985549929735be73b50b696481898))
* **permissions:** extract mcpGate from classifyGate ([d41a3cb](https://github.com/buchenberg/yaah/commit/d41a3cbb60842ef7d7925983b9f1f77ed2dd3227))
* **permissions:** fold approval posture into derived values (bead 133) ([e584f11](https://github.com/buchenberg/yaah/commit/e584f117b79d0a3060e64dabb24a0e203b2d13b2))
* **pipeline:** typed approval posture on the middleware ([d56e0e7](https://github.com/buchenberg/yaah/commit/d56e0e7bd77577f0ee04c12c910f5db67704babd))


### Tests

* **permissions:** posture conformance matrix for the gate evaluator ([eca0a9f](https://github.com/buchenberg/yaah/commit/eca0a9f55b1b4cd2d935cb489c8e56fa05012724))

## [0.166.1](https://github.com/buchenberg/yaah/compare/v0.166.0...v0.166.1) (2026-11-11)


### Bug Fixes

* **tools:** address schema-bounds review ([0e18dc4](https://github.com/buchenberg/yaah/commit/0e18dc4e2e3df36c6e7ef5237dab23b48810ef00))
* **tools:** make code clamps and schema bounds agree ([81cc8f6](https://github.com/buchenberg/yaah/commit/81cc8f6f5d6510a51736fb1d7a7d03180ed2c6f3))

## [0.166.0](https://github.com/buchenberg/yaah/compare/v0.165.1...v0.166.0) (2026-11-11)


### Features

* **tools:** declare a capability and danger policy for every built-in tool ([7ce1b83](https://github.com/buchenberg/yaah/commit/7ce1b8335555fa51cf19f38792a5b828179ff133))
* **tools:** declare a capability and danger policy for every built-in tool ([3d677d8](https://github.com/buchenberg/yaah/commit/3d677d8cf511563d24580b5fcd43c8b2c5139fc7))
* **tools:** normalize typed input shapes and reject conflicting edits ([10ae506](https://github.com/buchenberg/yaah/commit/10ae506081e797a0f5231958b457438241644df6))
* **tools:** normalize typed input shapes and reject conflicting edits ([02ff56a](https://github.com/buchenberg/yaah/commit/02ff56a5d05937669c7f6519ec3b3a99ae100a1e))
* **tools:** strict argument decoding for every built-in tool ([6cfcdf6](https://github.com/buchenberg/yaah/commit/6cfcdf6e4aaacbc7a12bc842b41a34842c41cb8e))
* **tools:** strict argument decoding for every built-in tool ([b2d052c](https://github.com/buchenberg/yaah/commit/b2d052c26689e25949500ae5c8d09ae57a896a9c))


### Bug Fixes

* **dispatch:** drop the duplicate proposal strategy validation ([96dc345](https://github.com/buchenberg/yaah/commit/96dc3454b42bc40aa435912802958c7361e99744))
* **tools:** bound exec timeouts and refuse program-selecting flags ([8d2b0e5](https://github.com/buchenberg/yaah/commit/8d2b0e53283826989937b090267d9411e79922e1))
* **tools:** bound exec timeouts and refuse program-selecting flags ([956c588](https://github.com/buchenberg/yaah/commit/956c5885a422353347676518980bc086be3615a9))
* **tools:** classify dry-run module ops and declare network policies ([33a9160](https://github.com/buchenberg/yaah/commit/33a9160208a2fb292558d854e4cd43584a4d7670))
* **tools:** refuse empty oldString alongside edits[] by key presence ([a6c1fc8](https://github.com/buchenberg/yaah/commit/a6c1fc8b5f4bcd7e7c3dcb8326f58137d743093d))
* **tools:** reject invalid arguments consistently across every tool ([8deae08](https://github.com/buchenberg/yaah/commit/8deae08406d6873192025caae5cba252436c0cb0))
* **tools:** reject invalid arguments consistently across every tool ([34997ae](https://github.com/buchenberg/yaah/commit/34997ae073c998d67338dff56f6599e50344188e))
* **tools:** reject unknown delegate and subagent_jobs arguments ([f64a3e2](https://github.com/buchenberg/yaah/commit/f64a3e2c27646343380d9c8e178c7635d0de7916))
* **tools:** reject unknown delegate and subagent_jobs arguments ([5f5ba38](https://github.com/buchenberg/yaah/commit/5f5ba38cbb0b1f514a059fe046818b29361c8bd4))
* **tools:** send background_process start and restart through the approval gate ([00cdd66](https://github.com/buchenberg/yaah/commit/00cdd66f5221eaeefdca5c6cf0c934525a8f7e84))
* **tools:** send background_process start and restart through the approval gate ([3372669](https://github.com/buchenberg/yaah/commit/3372669567cb4806035c8325d17db8e600b01087))


### Tests

* **tools:** assert the full delegate allowed-key list ([f56ea24](https://github.com/buchenberg/yaah/commit/f56ea2477e8f029f956477ed677102cc00f1961f))

## [0.165.1](https://github.com/buchenberg/yaah/compare/v0.165.0...v0.165.1) (2026-11-11)


### Code Refactoring

* **permissions:** delete the unwired path-rule middleware and SubAgentsOnly ([5ca806d](https://github.com/buchenberg/yaah/commit/5ca806dc096f17a87448788a92e25256a4d757bd))


### Documentation

* **permissions:** drop stale references to the deleted permission middleware ([744ffe0](https://github.com/buchenberg/yaah/commit/744ffe04c7537da82baf63f57b980042904e8146))

## [0.165.0](https://github.com/buchenberg/yaah/compare/v0.164.0...v0.165.0) (2026-11-11)


### Features

* **permissions:** guard harness configuration paths against agent writes ([b018fa0](https://github.com/buchenberg/yaah/commit/b018fa011786e48b1ff1b72e820f86d594e6f406))
* **permissions:** guard harness configuration paths against agent writes ([bb784af](https://github.com/buchenberg/yaah/commit/bb784af72c9bd5e1bac2bae166ba314ab7817f0f))


### Bug Fixes

* **permissions:** canonicalise harness paths before classification ([5443901](https://github.com/buchenberg/yaah/commit/5443901929d21889a81d37d2f1bdfb913d7993f6))
* **permissions:** refuse sandbox delta paths that escape the host tree ([d95afa2](https://github.com/buchenberg/yaah/commit/d95afa2761d42ee0407c292a47567bf92d1afc41))

## [0.164.0](https://github.com/buchenberg/yaah/compare/v0.163.0...v0.164.0) (2026-11-11)


### Features

* **mode:** complete the TUI mode selector ([7653d84](https://github.com/buchenberg/yaah/commit/7653d84dbacafe97574c03c5c14febf9d242d380))
* **mode:** REPL /mode and TUI :mode selector (mode-axis parity with ACP) ([ebef2a6](https://github.com/buchenberg/yaah/commit/ebef2a6834a4064c2a338b49313c37fbf8f470ac))

## [0.163.0](https://github.com/buchenberg/yaah/compare/v0.162.0...v0.163.0) (2026-11-11)


### Features

* **persona:** warn when a tools allowlist drops MCP tools ([b9719f3](https://github.com/buchenberg/yaah/commit/b9719f3ea8e25af3e0e2f388dc40da18a5f8be1f))


### Bug Fixes

* **mcp:** substitute ${VAR} in mcp_servers connection fields ([272985e](https://github.com/buchenberg/yaah/commit/272985e037ba245f0cfc8b5d9d7e0541ce83ee3a))
* **mcp:** substitute mcp_servers env vars; warn on persona MCP narrowing ([c843110](https://github.com/buchenberg/yaah/commit/c8431106537e5c4ac32a9489d86e13a5f3a02781))

## [0.162.0](https://github.com/buchenberg/yaah/compare/v0.161.0...v0.162.0) (2026-11-10)


### Features

* **roles:** W7 — schema-complete create defaults, unknown-tool pin, additive docs ([a36f39b](https://github.com/buchenberg/yaah/commit/a36f39bf8efc1d17a371a13ea8503cc7400a1eda))
* **roles:** W7 — schema-complete create defaults, unknown-tool pin, additive docs ([f16a058](https://github.com/buchenberg/yaah/commit/f16a058b4ef8de255571a8a59969a6a70657e80a))


### Bug Fixes

* **roles:** contract defaults polish from review ([dfb0f85](https://github.com/buchenberg/yaah/commit/dfb0f857f8ce79c8a30851ba7b531d2c6f370ce2))

## [0.161.0](https://github.com/buchenberg/yaah/compare/v0.160.0...v0.161.0) (2026-11-10)


### Features

* **roles:** W6 polling watcher hot-reloads the role registry on raw file edits ([4715ede](https://github.com/buchenberg/yaah/commit/4715ede5eb80a57ebabf931b7e4ce312902a1e57))
* **roles:** W6 polling watcher hot-reloads the role registry on raw file edits ([3c63bef](https://github.com/buchenberg/yaah/commit/3c63bef1e1c087a514230dcea2784b30ba27290b))


### Bug Fixes

* **roles:** rebuild role reloads from the dir union; honest watcher lifecycle ([74b91ac](https://github.com/buchenberg/yaah/commit/74b91ac4d41fd82f5b0849f25bfea54b99d0da07))

## [0.160.0](https://github.com/buchenberg/yaah/compare/v0.159.0...v0.160.0) (2026-11-10)


### Features

* **permissions:** W5.7 delegate inheritance — deny ceilings propagate to sub-agents ([41d9e68](https://github.com/buchenberg/yaah/commit/41d9e68ab3a546fdee3a4bc5b4cfb2629c1c1e20))
* **permissions:** W5.7 delegate inheritance — deny ceilings propagate to sub-agents ([f20fe28](https://github.com/buchenberg/yaah/commit/f20fe28455808386102b13ba6bdebc0c82eaa784))


### Bug Fixes

* **permissions:** seed the inherited ceiling into background dispatches ([38923e6](https://github.com/buchenberg/yaah/commit/38923e6ebe6cb08a61f6ecc1fc139e41f55d3168))

## [0.159.0](https://github.com/buchenberg/yaah/compare/v0.158.0...v0.159.0) (2026-11-10)


### Features

* **permissions:** W5 permission rulesets — engine, role frontmatter, global config ([3536da1](https://github.com/buchenberg/yaah/commit/3536da1d805c89c4f927733d0fbd541d360e9cf4))
* **permissions:** W5 permission rulesets — engine, role frontmatter, global config ([3e5fc0c](https://github.com/buchenberg/yaah/commit/3e5fc0c62680fa4f87ba882f8a768db660ef68d1))


### Bug Fixes

* **permissions:** address PR [#853](https://github.com/buchenberg/yaah/issues/853) review — resource domains, MCP narrowing, docs ([7423052](https://github.com/buchenberg/yaah/commit/7423052055278b28cbb8b4c07701442e67969539))

## [0.158.0](https://github.com/buchenberg/yaah/compare/v0.157.0...v0.158.0) (2026-11-10)


### Features

* **sessions:** W4 per-session model persistence — the pick rides the row ([185b624](https://github.com/buchenberg/yaah/commit/185b6246b138684449137e5023d98335bd364d39))


### Bug Fixes

* **sessions:** address PR [#851](https://github.com/buchenberg/yaah/issues/851) bot review — SetModel refuses an unusable provider ([d6a3eb9](https://github.com/buchenberg/yaah/commit/d6a3eb9483d8978861ff6911c5cbf5a405e70151))
* **sessions:** address PR [#851](https://github.com/buchenberg/yaah/issues/851) review — persona switches rewrite the pick; pick path never nils the provider ([d88fe25](https://github.com/buchenberg/yaah/commit/d88fe25aa6b44ede54932d59b5e3301e7e2d6735))

## [0.157.0](https://github.com/buchenberg/yaah/compare/v0.156.0...v0.157.0) (2026-11-10)


### Features

* **personas:** W2 prompt-replace — `system: replace` swaps the persona body in as the identity ([d643312](https://github.com/buchenberg/yaah/commit/d643312d099339358f1a3fd7565a09010910e97f))


### Bug Fixes

* **personas:** address PR [#849](https://github.com/buchenberg/yaah/issues/849) review — resume anchor, resume-switch splice, delegate-only warning, docs ([ca3a43e](https://github.com/buchenberg/yaah/commit/ca3a43e36702bd36453478a5a9195c755845ce82))

## [0.156.0](https://github.com/buchenberg/yaah/compare/v0.155.0...v0.156.0) (2026-11-10)


### Features

* **roles:** file-authority routing — persona files carry provider/model (parity W1) ([0ad8e6e](https://github.com/buchenberg/yaah/commit/0ad8e6ee8d9c1c53940624d6561b383ecc7a2edf))
* **roles:** file-authority routing — persona files carry provider/model (parity W1) ([d681682](https://github.com/buchenberg/yaah/commit/d681682236d0d43ea2c1fc24234fc4a52d11d269))


### Bug Fixes

* **memory:** survive the empty-vec0 window when searching session messages ([03e2e7f](https://github.com/buchenberg/yaah/commit/03e2e7f4f6e230caf764e961b6d8497a7e368be8))
* **personas:** directive supersedes earlier personas in the conversation (0.155.0 switch report) ([2d6dc61](https://github.com/buchenberg/yaah/commit/2d6dc611e4ce477a9278d7076cf218601827ffc8))
* **personas:** directive supersedes earlier personas in the conversation (0.155.0 switch report) ([fa07803](https://github.com/buchenberg/yaah/commit/fa0780307b44264312ed5c93f3e2bd2540f5639d))
* **personas:** gate the supersession clause on a real switch; neutral wording ([43fb8dc](https://github.com/buchenberg/yaah/commit/43fb8dcdc0c40dd2adef9d631dcefffc92dce503))
* **roles:** address W1 routing review findings ([96fa6f8](https://github.com/buchenberg/yaah/commit/96fa6f8da8650afc50d48d067762a4eb0c3d5701))

## [0.155.0](https://github.com/buchenberg/yaah/compare/v0.154.0...v0.155.0) (2026-11-10)


### Features

* **roles:** role-file mode key defaults to all (parity W3) ([19330a0](https://github.com/buchenberg/yaah/commit/19330a07f3685bf938690725813dda4f56c39ada))

## [0.154.0](https://github.com/buchenberg/yaah/compare/v0.153.0...v0.154.0) (2026-11-10)


### Features

* **personas:** decouple persona, mode, and approval into session axes ([c24f8f0](https://github.com/buchenberg/yaah/commit/c24f8f0f0149f0e58c7162385d35819eceec3a5a))
* **personas:** primary personas as role files + decouple persona/mode/approval (W0) ([622051f](https://github.com/buchenberg/yaah/commit/622051f7e745320444e01a0302b6b99ba2b84540))
* **personas:** primary personas defined by embedded role files ([49af8a8](https://github.com/buchenberg/yaah/commit/49af8a8127cf824210a92cf1f3189ccb6f11ec0b))
* **roles:** architect persona body — review method and report format ([18bfb47](https://github.com/buchenberg/yaah/commit/18bfb47089a07fe94dc4a77a4002d3fa5684c6ba))
* **roles:** architect read-only — inspection-set tools, no mutation ([a40cd28](https://github.com/buchenberg/yaah/commit/a40cd287ae36e80821c0e61bd2b7f172be2f5bb6))
* **roles:** architect records settled directions as plans ([60aaceb](https://github.com/buchenberg/yaah/commit/60aaceba364c43acd3e9f9034aaa81bdafb4998a))
* **roles:** explicit mode keys and architect primary persona draft ([27fe8ae](https://github.com/buchenberg/yaah/commit/27fe8ae02169b344d13748c74d776b3c8ece3b83))


### Bug Fixes

* **personas:** review follow-ups — stale comments, architect copy, migration note, dead code ([e47d7b3](https://github.com/buchenberg/yaah/commit/e47d7b30959825cff7103f800bc1f94e6dac3854))
* **roles:** drop plan from architect's sub-agent tool belt ([bdfb2ee](https://github.com/buchenberg/yaah/commit/bdfb2eebb7ff20e27a31909d2a651b408d157266))


### Documentation

* **plans:** add the opencode-family parity plan and its W0 decouple plan ([3952ea0](https://github.com/buchenberg/yaah/commit/3952ea00630f4dd616beb0fbd636c66518666ade))


### Tests

* **personas:** registry-loaded read_only coverage (PR [#841](https://github.com/buchenberg/yaah/issues/841) review) ([85276f4](https://github.com/buchenberg/yaah/commit/85276f4b8e72eee52ce37bef5860b6d81a253af3))

## [0.153.0](https://github.com/buchenberg/yaah/compare/v0.152.1...v0.153.0) (2026-11-09)


### Features

* **agents:** primary personas — role files define the orchestrator via mode: primary|subagent|all (yaah-21uk) ([9011925](https://github.com/buchenberg/yaah/commit/9011925bf01da04cdeb17b6c9e2d412f034ba93f))

## [0.152.1](https://github.com/buchenberg/yaah/compare/v0.152.0...v0.152.1) (2026-11-08)


### Bug Fixes

* **pubsub:** close Publish race and subscribe-after-close leak (yaah-8jou.1/.2) ([e93d58a](https://github.com/buchenberg/yaah/commit/e93d58ab5d9afe5508093fc253857904e3e4db3e))
* **pubsub:** drop Publish reorder — send-on-closed was not reachable (review) ([fe36fc0](https://github.com/buchenberg/yaah/commit/fe36fc07d572292230706e432c45b37b4c1ec4db))
* **pubsub:** Subscribe on a closed broker returned a channel that never closes ([ea8803b](https://github.com/buchenberg/yaah/commit/ea8803b3606dec3e0234b0c4c4ae0bcf9aa92313))

## [0.152.0](https://github.com/buchenberg/yaah/compare/v0.151.1...v0.152.0) (2026-11-07)


### Features

* **dispatch:** adopt retained-output substrate for worktree proposals ([deece7b](https://github.com/buchenberg/yaah/commit/deece7b04156e3a8738897460d392e52a33d7ad0))
* **dispatch:** adopt retained-output substrate for worktree proposals ([3bc6492](https://github.com/buchenberg/yaah/commit/3bc6492bf1e8996c9068e443b268afefabbf6f50))


### Bug Fixes

* **dispatch:** return a usable seal payload with a nil error ([c300041](https://github.com/buchenberg/yaah/commit/c300041ebb5816ac9768de0ad1e424e714437218))
* **dispatch:** tighten rehydrate boundaries and degrade transcript corruption ([759c22e](https://github.com/buchenberg/yaah/commit/759c22e4c70a84faa5b23965611979b7f4a2f1b7))

## [0.151.1](https://github.com/buchenberg/yaah/compare/v0.151.0...v0.151.1) (2026-11-07)


### Documentation

* tighten README and document retained-run details ([e872e0f](https://github.com/buchenberg/yaah/commit/e872e0fcffb654a85f14e11272c778331b57376a))
* tighten README and document retained-run details ([84b2c91](https://github.com/buchenberg/yaah/commit/84b2c91f38fdd32bbe8b71eb19d193fffd088d2d))

## [0.151.0](https://github.com/buchenberg/yaah/compare/v0.150.0...v0.151.0) (2026-11-07)


### Features

* **dispatch:** stop_reason, fresh seeded system prompt, continuation notes ([d92e584](https://github.com/buchenberg/yaah/commit/d92e5846eb3ddde332a56b52cdb5600e0125b79f))
* **dispatch:** stop_reason, fresh seeded system prompt, continuation notes ([d075865](https://github.com/buchenberg/yaah/commit/d075865d6b68401996ba0e6a19cf1114dd0dcbcb))


### Bug Fixes

* **dispatch:** address review findings on stop_reason and seeding ([173023d](https://github.com/buchenberg/yaah/commit/173023daa1b70ce42f1f9201d51d44c00341c16f))
* **dispatch:** let a terminal error win over a stale max_tokens finish ([ef2c9e5](https://github.com/buchenberg/yaah/commit/ef2c9e5dc3fdf01fd83e45c333c5e9c8afcc5038))
* **dispatch:** name the live workspace root in re-run prompts ([fedcdf8](https://github.com/buchenberg/yaah/commit/fedcdf835251a5fd005b57a69a966be5af09a446))

## [0.150.0](https://github.com/buchenberg/yaah/compare/v0.149.0...v0.150.0) (2026-11-07)


### Features

* **dispatch:** retained-result threading and durable worktree proposals ([3ff3066](https://github.com/buchenberg/yaah/commit/3ff3066b6c9ab1751935ec0c326e92608efac9c0))
* **dispatch:** retained-result threading and durable worktree proposals ([3640406](https://github.com/buchenberg/yaah/commit/36404066ad2214ad825669a7cb982b5f6f1331f2))


### Bug Fixes

* **dispatch:** address review findings on threading and durable proposals ([aa97486](https://github.com/buchenberg/yaah/commit/aa97486b525c042ad844d89433eccb3626f6aa02))
* **dispatch:** advertise continue/fork in the proposal next list ([eaaed97](https://github.com/buchenberg/yaah/commit/eaaed97abd6da88e5d2c68d4404d96e5ece0d859))

## [0.149.0](https://github.com/buchenberg/yaah/compare/v0.148.1...v0.149.0) (2026-11-07)


### Features

* **dispatch:** sub-agent continue/fork from a retained proposal ([25c7d1b](https://github.com/buchenberg/yaah/commit/25c7d1b6f613413bf5dc77ac7669069e197f14ce))


### Documentation

* document sub-agent continue/fork across the user-facing docs ([56dd6e0](https://github.com/buchenberg/yaah/commit/56dd6e0845fb2025019fdcf0583ad67b1a489336))

## [0.148.1](https://github.com/buchenberg/yaah/compare/v0.148.0...v0.148.1) (2026-11-07)


### Bug Fixes

* memory dim-mismatch fallback, validator slot visibility, three-way drift authority ([58a6b7f](https://github.com/buchenberg/yaah/commit/58a6b7fc326ca498fcc7352e3ff1c9b3ca0fc53f))
* memory dim-mismatch fallback, validator slot visibility, three-way drift authority ([b9cb670](https://github.com/buchenberg/yaah/commit/b9cb6704b644d569c8f33e0e4075b4fe9acd7f3f))

## [0.148.0](https://github.com/buchenberg/yaah/compare/v0.147.0...v0.148.0) (2026-11-07)


### Features

* **memory:** re-embed stale and NULL message embeddings on startup ([5e4d56a](https://github.com/buchenberg/yaah/commit/5e4d56aab12bd56afd52bbbb932c4faee8fc546e))
* **memory:** session context and hybrid union for session message search ([79e1d1a](https://github.com/buchenberg/yaah/commit/79e1d1a7fc13f494c211bc5292153a5a5d3ec1be))
* **memory:** vec0 (sqlite-vec) index for session message search ([7d5c683](https://github.com/buchenberg/yaah/commit/7d5c683cfb48c7a40aad4f7b5d3a7b55426453d0))
* **memory:** vec0 (sqlite-vec) index for session message search (yaah-8mxk) ([f94911e](https://github.com/buchenberg/yaah/commit/f94911e507b8449d6a11f1a172a49f260ae12701))


### Bug Fixes

* **memory:** address review — exclude superseded from re-mirror, label keyword fallback ([7880976](https://github.com/buchenberg/yaah/commit/788097695e7825259ee3cefaea4e5cb83338c876))
* **memory:** address review — repair missing vec0 rows, guard empty id, split backfill ([d00c4e1](https://github.com/buchenberg/yaah/commit/d00c4e1222badc37aa8dcef33bea417c55e08615))
* **memory:** re-mirror memory rows whose vec0 row is missing after a crash ([aca3fc4](https://github.com/buchenberg/yaah/commit/aca3fc4b0ab34fff614867eca54b035088cf2d4c))


### Tests

* **memory:** fix race in TestReembedStaleMessageEmbeddings_RemirrorsMissingRow ([9a77133](https://github.com/buchenberg/yaah/commit/9a771338af9428a04733237c0d4d36c7d68fd931))
* **memory:** make addMessageAndWait wait for the vec0 mirror, not just the BLOB ([66d03a8](https://github.com/buchenberg/yaah/commit/66d03a8475746a0cfe5278ac5a9dc3dd34ef2b7c))

## [0.147.0](https://github.com/buchenberg/yaah/compare/v0.146.1...v0.147.0) (2026-11-07)


### Features

* **memory:** vec0 (sqlite-vec) index for semantic memory search ([4c91bcd](https://github.com/buchenberg/yaah/commit/4c91bcdef628fcc260d2e002596cf6f257393d52))


### Bug Fixes

* **memory:** address review — backfill index on create, atomic delete, graceful fallback ([bc14a45](https://github.com/buchenberg/yaah/commit/bc14a45bce04c8f37ea0f2bb762c1cb9cca28429))

## [0.146.1](https://github.com/buchenberg/yaah/compare/v0.146.0...v0.146.1) (2026-11-06)


### Code Refactoring

* split internal/memory/memory.go (1533 lines) into 6 focused files ([b3d9071](https://github.com/buchenberg/yaah/commit/b3d90718ffe18c8740869ed921377cb299ab3804))


### Documentation

* fix stale references to the deleted memory.go ([c31ee0e](https://github.com/buchenberg/yaah/commit/c31ee0ee70a747e66e563d4d8db8e19bae7d0c39))

## [0.146.0](https://github.com/buchenberg/yaah/compare/v0.145.0...v0.146.0) (2026-11-06)


### Features

* **memory:** apply query/document prefixes on the http embedder ([541a5b8](https://github.com/buchenberg/yaah/commit/541a5b8160c0d0da30ef1981136c14d843aa9277))
* **memory:** apply query/document prefixes on the http embedder ([d4487d2](https://github.com/buchenberg/yaah/commit/d4487d2fa48284e36429dc42a488a33da6dcfbea))


### Bug Fixes

* **tools:** embed skill-search queries via EmbedQuery ([42c60ab](https://github.com/buchenberg/yaah/commit/42c60abf6fd0c01dd816015dba36e1e02a35a832))

## [0.145.0](https://github.com/buchenberg/yaah/compare/v0.144.0...v0.145.0) (2026-11-06)


### Features

* **runs:** protocol-neutral run record (yaah-okj0.1) ([9642d9b](https://github.com/buchenberg/yaah/commit/9642d9bc40b87cd589a93ebd034f31c594ccecaf))
* **runs:** protocol-neutral run record for task-style surfaces (yaah-okj0.1) ([c223a7f](https://github.com/buchenberg/yaah/commit/c223a7fa9eab698345ac3e0c8dcabda01120347c))


### Documentation

* **architecture:** run record section — the four neutrality constraints (yaah-okj0.1) ([ee7baa1](https://github.com/buchenberg/yaah/commit/ee7baa1ea732cae308c472de1f97a3de2173e9b6))
* **code-organization:** name internal/runs in the package tree (parity) ([195a591](https://github.com/buchenberg/yaah/commit/195a5912b162a6d8318b2a7ce7b45ebbc7d9be11))

## [0.144.0](https://github.com/buchenberg/yaah/compare/v0.143.3...v0.144.0) (2026-11-06)


### Features

* **tui:** name the containment mechanism in the infopane ([4ab2cba](https://github.com/buchenberg/yaah/commit/4ab2cbafb7549122262c69ad1956471c86867758))


### Bug Fixes

* **tui:** enforce the one-word contract on every containment path ([bb9b225](https://github.com/buchenberg/yaah/commit/bb9b22558a1c5c2c4a9f4932f3198cf61e32cbec))

## [0.143.3](https://github.com/buchenberg/yaah/compare/v0.143.2...v0.143.3) (2026-11-06)


### Code Refactoring

* **cmd:** split the assemble wiring stage into focused concerns (yaah-mp04) ([ca1fd4f](https://github.com/buchenberg/yaah/commit/ca1fd4ff9b990872f4a01731d940f3a22247dde2))


### Documentation

* **cmd:** fold assemble's two doc paragraphs into one (PR [#810](https://github.com/buchenberg/yaah/issues/810) review) ([093703a](https://github.com/buchenberg/yaah/commit/093703a37c232eb83b45afd3a53645d0c2757c19))

## [0.143.2](https://github.com/buchenberg/yaah/compare/v0.143.1...v0.143.2) (2026-11-06)


### Bug Fixes

* **substrate:** clone the Data map in SetBaseline (PR [#808](https://github.com/buchenberg/yaah/issues/808) review round 2) ([e24b52e](https://github.com/buchenberg/yaah/commit/e24b52ef6bd281314228ad9b36546d4f66d30fb9))
* **substrate:** defensive copies on the exported sandbox seams (PR [#808](https://github.com/buchenberg/yaah/issues/808) review) ([34a16d4](https://github.com/buchenberg/yaah/commit/34a16d4045da58e5171eb34d01ff005b2123f9fb))


### Code Refactoring

* **tools:** move retained-dispatch lane into internal/dispatch (yaah-5d85, slice 3/3) ([443b450](https://github.com/buchenberg/yaah/commit/443b45047833cf0048fa56c01933a2018b75d619))
* **tools:** move retained-dispatch lane into internal/dispatch (yaah-5d85, slice 3/3) ([ffe20fa](https://github.com/buchenberg/yaah/commit/ffe20faf8277d8eac8d6dafd729529e7e0433e9b))

## [0.143.1](https://github.com/buchenberg/yaah/compare/v0.143.0...v0.143.1) (2026-11-06)


### Code Refactoring

* **tools:** move workspace/path-validator port into substrate (yaah-5d85, slice 2/3) ([126a7de](https://github.com/buchenberg/yaah/commit/126a7de576d47ab571c8a81da461fe4a250bbec9))
* **tools:** move workspace/path-validator port into substrate (yaah-5d85, slice 2/3) ([4a03476](https://github.com/buchenberg/yaah/commit/4a034761b253c4586f3da2795dfac10e3fcef932))


### Documentation

* **plans:** add modularization wave 2 plan (yaah-5d85) ([e4e30ad](https://github.com/buchenberg/yaah/commit/e4e30ade16416ebcacd359d05fc4dc80f2a75ba0))

## [0.143.0](https://github.com/buchenberg/yaah/compare/v0.142.0...v0.143.0) (2026-11-06)


### Features

* **roles:** grant PR [#802](https://github.com/buchenberg/yaah/issues/802) file-tool cluster to developer roles ([e99dd96](https://github.com/buchenberg/yaah/commit/e99dd96c7037d699516d636d9c8d51600290418c))
* **roles:** grant PR [#802](https://github.com/buchenberg/yaah/issues/802) file-tool cluster to developer roles ([afbebf0](https://github.com/buchenberg/yaah/commit/afbebf0d415c51f055501c8c5a95ae48eb09681e))

## [0.142.0](https://github.com/buchenberg/yaah/compare/v0.141.1...v0.142.0) (2026-11-06)


### Features

* **tools:** add append and ranged-read workspace primitives ([bba2f6b](https://github.com/buchenberg/yaah/commit/bba2f6bf60a12625b3ab64cc94854ace069b9186))
* **tools:** add file operation cluster ([7d78cd9](https://github.com/buchenberg/yaah/commit/7d78cd9c52876cd9640f47550dd63bf6b3103845))
* **tools:** add file operation cluster (append, tail, tree, checksum, find, bulk) ([64b7038](https://github.com/buchenberg/yaah/commit/64b7038034ad2e73b405393fa431a82ad2b62d3a))


### Bug Fixes

* **tools:** address file-tools review findings ([c531731](https://github.com/buchenberg/yaah/commit/c5317319122b968441ef11fccccb2305fc3a159c))
* **tools:** address fourth review round ([5a8624e](https://github.com/buchenberg/yaah/commit/5a8624e1155ef805abf6c384d1afd121da7e0980))
* **tools:** address second review round ([45ed6f9](https://github.com/buchenberg/yaah/commit/45ed6f9cf9c516c3d685b47fe6432d002dcf658a))
* **tools:** address third review round ([0a846b3](https://github.com/buchenberg/yaah/commit/0a846b3da3e75de289737d8e2609fc53631aba21))
* **tools:** keep complete destination on partial move errors ([73c54a0](https://github.com/buchenberg/yaah/commit/73c54a05830dfef2362403f2903a2b4c0a8b1895))


### Tests

* **tools:** keep file-tool arguments portable to Windows ([228db2b](https://github.com/buchenberg/yaah/commit/228db2bef08011c6c65cdc31c36cb5c407792540))

## [0.141.1](https://github.com/buchenberg/yaah/compare/v0.141.0...v0.141.1) (2026-11-05)


### Bug Fixes

* address PR review round 2 (discard classification, log throttle, data.json regen) ([3e60732](https://github.com/buchenberg/yaah/commit/3e607328974c08955c58b3446d3797fed57353a6))
* address PR review round 3 (self-contained pin rationale, nil-guarantee seam) ([78d92da](https://github.com/buchenberg/yaah/commit/78d92da0086c69233fabe9be221e246ecf38fc78))
* **recovery:** zombie scope retirement + models.dev catalog snapshot (yaah-95ri.7, yaah-rzyg p1) ([e06d120](https://github.com/buchenberg/yaah/commit/e06d120ae53c1287b694316179c41f4544b2bff9))

## [0.141.0](https://github.com/buchenberg/yaah/compare/v0.140.0...v0.141.0) (2026-11-05)


### Features

* **acp:** yaah/wake notification for idle watch fires (yaah-95ri.15) ([f9493ba](https://github.com/buchenberg/yaah/commit/f9493baf03e0a7843dbfa8185681893c4092715f))
* **config:** gate idle wake turns per session (yaah-95ri.16) ([ed2e4a1](https://github.com/buchenberg/yaah/commit/ed2e4a12e457a313381c27464f8319c4c43e7aec))
* **wake:** follow-up hardening for wait/watch (yaah-95ri.9-.16) ([9900c0c](https://github.com/buchenberg/yaah/commit/9900c0cc691544e14e3bc3b01d7bb0412b753ad9))
* **wake:** OTel spans and hook events for wait/watch (yaah-95ri.10) ([528e564](https://github.com/buchenberg/yaah/commit/528e564152366d41587c5124a4e4b64f6b61e152))
* **wake:** per-source poll ceilings and a clock seam (yaah-95ri.12) ([066d6f1](https://github.com/buchenberg/yaah/commit/066d6f12946dc5ebfe92e1c8eeddc544acd30746))
* **wake:** typed evidence envelope for wait/watch (yaah-95ri.9) ([7576fc0](https://github.com/buchenberg/yaah/commit/7576fc0a48ece0175fa0a6d86ad48855d2e52b17))
* **wake:** watch ownership claim and last-resume-wins delivery (yaah-95ri.11) ([38dc758](https://github.com/buchenberg/yaah/commit/38dc758ad72fafc9cf6128cbb56e467f96fc2aa5))


### Bug Fixes

* **wake:** address follow-up review findings ([421106e](https://github.com/buchenberg/yaah/commit/421106e2302ecae29d9bc4b750b843a2ad0e679c))
* **wake:** do not re-release an already-delivered digest ([d9aa2f0](https://github.com/buchenberg/yaah/commit/d9aa2f0aca8fa5b5ccf23a8d69b21ae2bf3e484f))
* **wake:** forget delivered markers on reuse and normal delivery ([3b12c38](https://github.com/buchenberg/yaah/commit/3b12c38b68f20b7a75c99228a6d9b4a664424e55))
* **wake:** release undelivered fire leases on close ([d2cbca5](https://github.com/buchenberg/yaah/commit/d2cbca5a5e6d796d0e77dd684e0cb093455319de))
* **wake:** snapshot rehydrated watch info before the poller starts ([43e7561](https://github.com/buchenberg/yaah/commit/43e7561c791f8362236f54998fa59068455d1ffa))


### Documentation

* **wake:** record the predicate-schema decision (yaah-95ri.13) ([8647966](https://github.com/buchenberg/yaah/commit/86479667b5819e6fa87bef53eeb17b1a20901d49))
* **wake:** settle HTTP predicate isolation posture (yaah-95ri.14) ([2374b3b](https://github.com/buchenberg/yaah/commit/2374b3b478f54c2401fdf95af1cb833075ef2178))

## [0.140.0](https://github.com/buchenberg/yaah/compare/v0.139.0...v0.140.0) (2026-11-05)


### Features

* **tools:** event-driven wait_for/watch wakeups (yaah-95ri.8) ([deb016e](https://github.com/buchenberg/yaah/commit/deb016ec7e63841215dd0ed65eef4ad4b99fc20d))


### Bug Fixes

* address wake/watch review findings ([56b595a](https://github.com/buchenberg/yaah/commit/56b595af0fc08660d4e0e6e0de153bf1ee7d2036))
* bound digest teardown and keep root-anchored globs ([5e0cf78](https://github.com/buchenberg/yaah/commit/5e0cf7823d5e519e4516a61b2bca135cdc8d0bf6))
* **tools:** reject root-anchored file predicates explicitly ([00326b2](https://github.com/buchenberg/yaah/commit/00326b2cb27031877bbe917bee14129d9e7cb772))


### Tests

* **tools:** pin the root-anchored file pattern refusal ([0cb8100](https://github.com/buchenberg/yaah/commit/0cb8100fbaada2ceb0ce5c9a48cc48f19a361dd5))

## [0.139.0](https://github.com/buchenberg/yaah/compare/v0.138.0...v0.139.0) (2026-11-05)


### Features

* **tools:** add explicit mkdir; keep transfers' parent rule ([d27449d](https://github.com/buchenberg/yaah/commit/d27449de7346b002022afe5884be2597e2986877))
* **tools:** add move/copy tools for byte-exact file operations (yaah-6yqc) ([c99d14e](https://github.com/buchenberg/yaah/commit/c99d14e5df94c9e7c311883929c27c40afd4fad6))
* **tools:** add recursive removal to rmdir ([bccc8a7](https://github.com/buchenberg/yaah/commit/bccc8a71c3c88ed68b9777a260ed45c31f8a6c03))
* **tools:** add rmdir and make delete file-only ([5ebb337](https://github.com/buchenberg/yaah/commit/5ebb337b13f59f7300d75f44a66c08942ba94c5e))
* **tools:** move/copy tools for byte-exact file operations ([83f6ae2](https://github.com/buchenberg/yaah/commit/83f6ae2426ac367451e4e0b3ffe6de91b3cc5b03))


### Bug Fixes

* address review round 5 on role audit and rmdir evidence ([26e6fab](https://github.com/buchenberg/yaah/commit/26e6fab3d75087749f68fb9ffaacc0c013550357))
* **tools:** address review round 2 for move/copy ([95732a1](https://github.com/buchenberg/yaah/commit/95732a1b7843794160c065eebd32488cff7397c8))
* **tools:** address review round 3 for move/copy ([0d67cee](https://github.com/buchenberg/yaah/commit/0d67ceed1feccebdf1be2955d28c71bf7cd6a0b3))
* **tools:** address review round 4 and Windows CI ([cac6eb3](https://github.com/buchenberg/yaah/commit/cac6eb33dfcccdc01f12dc37ac1d313f58b2ea59))
* **tools:** harden move/copy - regular files only, symlink refusal, EXDEV fallback, sandbox mode parity (review round 1) ([68826cc](https://github.com/buchenberg/yaah/commit/68826cc9e017a402e9bd0e71951468055c54b7b6))
* **tools:** preserve the rmdir failure marker when bounding detail ([5cb1f3c](https://github.com/buchenberg/yaah/commit/5cb1f3c73de239e9add3cada842369140bca3350))


### Tests

* **roles:** audit subagent tool belts ([fc1c43d](https://github.com/buchenberg/yaah/commit/fc1c43d9f01f3b77c5def04c26daa57656fe0e75))

## [0.138.0](https://github.com/buchenberg/yaah/compare/v0.137.2...v0.138.0) (2026-11-05)


### Features

* **agent:** extract TraceSink/ScopeSource seam across engine config surfaces (yaah-uo1z) ([daf55e4](https://github.com/buchenberg/yaah/commit/daf55e45955f08f02d46cc5f70a9a79fb49b3c87))
* **budget:** raise the dispatch iteration ceiling to 100 ([425296d](https://github.com/buchenberg/yaah/commit/425296d7252e49cae702e567f306b653dcbc275d))
* **llm:** own the engine LLM seam - StreamChunk in internal/types, injected heartbeat (yaah-9rcg) ([252f0f6](https://github.com/buchenberg/yaah/commit/252f0f6da4f941284a36202383b3c66b368202dc))
* **runner:** split runner.go god file into concern-named files (yaah-spam) ([e33f8d4](https://github.com/buchenberg/yaah/commit/e33f8d4c4c2cf736dd15096e9864ae39845cc59d))
* **tools:** extract internal/tools/substrate, slice 1 of 3 (yaah-5d85) ([ca3bd3d](https://github.com/buchenberg/yaah/commit/ca3bd3db839a3ce54240df2bc0d380cc34025bb1))
* **wiring:** decompose buildLoopInfra into focused constructors (yaah-mp04) ([3ca4043](https://github.com/buchenberg/yaah/commit/3ca404389b3bc43d53a2ad84297381fd3a976ec7))
* **xpxz:** modularization wave 1 — runner.go split, tool substrate extraction, buildLoopInfra decomposition ([ce33cd4](https://github.com/buchenberg/yaah/commit/ce33cd4ad4608ad5fc562fb43eb8a512f541666c))
* **xpxz:** wave 2 - trace-scope seam and engine LLM seam (yaah-uo1z yaah-9rcg) ([6cb3d34](https://github.com/buchenberg/yaah/commit/6cb3d34d9c68358301bc98304e49c69b752210e4))


### Bug Fixes

* **llm:** default SessionIDFn/Heartbeat on the client reuse path; harden trace-sink nil test (yaah-9RCG yaah-UO1Z review) ([b14293b](https://github.com/buchenberg/yaah/commit/b14293bfdcab834aecfe6775cbbd239f050d5b8b))
* **llm:** default the client seams on every reuse path (review round 2) ([a8b1519](https://github.com/buchenberg/yaah/commit/a8b1519ed82fc9f37a0e7edccdf71dd835a50b1f))
* **runner:** pin shipped-role budgets to the bumped developer limits ([e7519b8](https://github.com/buchenberg/yaah/commit/e7519b828901254c961262b1826325f6189d79d0))
* **xpxz:** address review round 1 - formatBytes overflow guard, stage comment accuracy, stale role budget docs ([42168a1](https://github.com/buchenberg/yaah/commit/42168a1677e20cf5570cc51b11354064bff403b6))


### Documentation

* **subagents:** correct developer timeout to the shipped built-in 900s ([c8ae662](https://github.com/buchenberg/yaah/commit/c8ae662d45ed3fabb463aeb05da8a81db74488ff))

## [0.137.2](https://github.com/buchenberg/yaah/compare/v0.137.1...v0.137.2) (2026-11-05)


### Documentation

* **memory:** scope the TrainContext 0-sentinel note to the loaded case (round-9 review) ([297259f](https://github.com/buchenberg/yaah/commit/297259ff6a30afbbb6edae74189cbd1ac813cf5e))

## [0.137.1](https://github.com/buchenberg/yaah/compare/v0.137.0...v0.137.1) (2026-11-05)


### Bug Fixes

* **memory:** clamp NUbatch alongside NBatch; test asserts the clamp took (yaah-x58j) ([72b468d](https://github.com/buchenberg/yaah/commit/72b468dfe616a815c9363993d77d97008bee6d48))
* **memory:** clamp the gguf decode window to the model's train context (yaah-x58j) ([05512eb](https://github.com/buchenberg/yaah/commit/05512ebc08f859a6406e74559f773671dcf258f5))
* **memory:** expose TrainContext from the embedder; drop the test's second model load (yaah-x58j) ([8265696](https://github.com/buchenberg/yaah/commit/8265696ba8e745e199ddbdf1d7286c55fbf188a5))
* **memory:** install the silent llama log callback before the backend scan ([87a64ca](https://github.com/buchenberg/yaah/commit/87a64ca7ca158ccd956f2df49091a4a606662493))
* **memory:** install the silent llama log callback before the backend scan ([f80bd28](https://github.com/buchenberg/yaah/commit/f80bd28f375ec141cbbe6d73c49ecb3dd3ac3215))
* **memory:** level-aware llama log hook — capture abort evidence (yaah-x58j) ([eff609a](https://github.com/buchenberg/yaah/commit/eff609a61ebb8ab2c3a263a2884b67d1c2da126f))
* **memory:** review pass on the gguf silencing (yaah-x58j) ([edd5322](https://github.com/buchenberg/yaah/commit/edd5322693217c0d02bedd60ab5c044dfb5ae659))
* **memory:** review round 2 on the gguf guard (yaah-x58j) ([7cffa48](https://github.com/buchenberg/yaah/commit/7cffa48fc1efc96e8f3f96f3df0f100d3abcc814))
* **memory:** review round 5 on the gguf logging (yaah-x58j) ([332a796](https://github.com/buchenberg/yaah/commit/332a796e64337e379a8eec403e52567d59430b08))


### Tests

* **memory:** a malformed YAAH_GGUF_PROBE_TIMEOUT fails loudly (yaah-x58j) ([3d31cb5](https://github.com/buchenberg/yaah/commit/3d31cb5708d2dacae2b35696ab08cb418de08ebb))
* **memory:** drop the unused probe embedding (staticcheck SA4006) ([b1c7551](https://github.com/buchenberg/yaah/commit/b1c7551790f08b08039c431dfba0408b96954d26))
* **memory:** review round 3 on the silent-load guard (yaah-x58j) ([a32f472](https://github.com/buchenberg/yaah/commit/a32f472f604220699fc5b6222121d52cb933dad3))
* **memory:** review round 4 on the silent-load guard (yaah-x58j) ([f604b8e](https://github.com/buchenberg/yaah/commit/f604b8e1aeec013df4e5ba3851ad66676c5b3bc4))

## [0.137.0](https://github.com/buchenberg/yaah/compare/v0.136.0...v0.137.0) (2026-11-05)


### Features

* bump goatherd-runtime to v0.23.0; adapt to the arch-audit P1 fixes ([7dbc5aa](https://github.com/buchenberg/yaah/commit/7dbc5aa3af50cc2381ec6ceefee81afd8e7bba80))


### Bug Fixes

* address-less quarantine line printed the owner twice ([01afeb0](https://github.com/buchenberg/yaah/commit/01afeb094492a8fd9194a3ccbffe819618cc40d2))
* PR [#785](https://github.com/buchenberg/yaah/issues/785) review round 1 — quarantine paths, halt ordering, shepherd report ([4aecf27](https://github.com/buchenberg/yaah/commit/4aecf27eec3f2916349504a1a0d44d543a46e05c))
* PR [#785](https://github.com/buchenberg/yaah/issues/785) review round 2 — quarantine entry polish ([9a0ac05](https://github.com/buchenberg/yaah/commit/9a0ac054584b52aa280c58982c0adc5c84fc3aad))

## [0.136.0](https://github.com/buchenberg/yaah/compare/v0.135.0...v0.136.0) (2026-11-05)


### Features

* **acp:** add command palette, structured subagents, and auth logout ([ac39743](https://github.com/buchenberg/yaah/commit/ac39743db996aa006eab93336738442f5be7a758))
* **acp:** add plan/build modes and reject dropped media ([44e246b](https://github.com/buchenberg/yaah/commit/44e246b63ba34c8f5a1f833f5813452f82627537))
* **acp:** add plan/build modes and reject dropped media ([c3bda44](https://github.com/buchenberg/yaah/commit/c3bda44bbd9f6aeb8a05b3313229073b30106340))
* **acp:** bridge client filesystem and terminal capabilities ([cdcee64](https://github.com/buchenberg/yaah/commit/cdcee64655fbed9b8c5cff76a32dfbbe12d19ccf))
* **acp:** bridge client filesystem and terminal capabilities ([dd54214](https://github.com/buchenberg/yaah/commit/dd54214610183ff7aa9b6b91b667fa402733f9bf))
* **acp:** command palette, structured subagents, and auth logout ([efa3d34](https://github.com/buchenberg/yaah/commit/efa3d34b8125f3303d8650a530da309b6530e5d4))
* **acp:** expose mode as a config option and add UI switches ([0f786bf](https://github.com/buchenberg/yaah/commit/0f786bfacc13e5617c933c8ed36d0427aaf767c8))
* **acp:** expose mode as a config option and add UI switches ([1f5304b](https://github.com/buchenberg/yaah/commit/1f5304b163552cceadd28c3a84275dd086c17174))
* **bench:** add a two-task long-horizon suite ([12a2d5d](https://github.com/buchenberg/yaah/commit/12a2d5d707f7bbcd8d3dce01efaa03f01faac1e0))
* **bench:** add a two-task long-horizon suite ([03b7769](https://github.com/buchenberg/yaah/commit/03b7769a595e9c754bed862dcac9994ce16114ec))
* **conflict:** aggregate conflict evidence for prevention ([5aa289f](https://github.com/buchenberg/yaah/commit/5aa289f4f35c855e79c41333425b09d5db72fbda))
* **conflict:** aggregate conflict evidence for prevention ([8a0b527](https://github.com/buchenberg/yaah/commit/8a0b5272e9e0976bc860427cf5334d9eda3fe7fd))
* **container:** durable proposals, per-role doctor, container pruning ([af7bd47](https://github.com/buchenberg/yaah/commit/af7bd47fabb816a9463e6ea7c23be472ec28665a))
* **container:** durable proposals, per-role doctor, container pruning ([2b36061](https://github.com/buchenberg/yaah/commit/2b36061fb48557dceba66d51011d2c6641db8055))
* **container:** retain proposals in container sessions ([67d94de](https://github.com/buchenberg/yaah/commit/67d94de25e919280669a455b83beb5b2c40335ce))
* **container:** retain proposals in container sessions ([42bf395](https://github.com/buchenberg/yaah/commit/42bf3954179218ea2800dc26568aede8ab31e898))
* **container:** seal proposals from the snapshot change set ([6d04730](https://github.com/buchenberg/yaah/commit/6d04730eb57cec080d4acb42ea4a5c749c91dc87))
* **container:** seal proposals from the snapshot change set ([750e505](https://github.com/buchenberg/yaah/commit/750e5058e63311def1561bbbc8158d0df5bf0384))
* **container:** settle container proposals as a GitDelta manifest ([a64a30e](https://github.com/buchenberg/yaah/commit/a64a30ef0bb070b1928e27a255389d96cfc0aa3e))
* **container:** settle proposals as a GitDelta manifest ([58c1410](https://github.com/buchenberg/yaah/commit/58c1410fb8dbe5d8a1336f206f04f47c7007d446))
* **container:** sibling report worlds in container sessions ([2f80b38](https://github.com/buchenberg/yaah/commit/2f80b387d8c7bbe05f4e6b6807b9f4fdf88c0338))
* **container:** sibling report worlds in container sessions ([2341831](https://github.com/buchenberg/yaah/commit/2341831b6f69ca3abfcf343ae1412ca3895f645d))
* **dispatch-world:** report-lane container worlds (yaah-ihfh.3) ([380db3e](https://github.com/buchenberg/yaah/commit/380db3ed5b42dc697a735ec63b0ae3c38161c7c2))
* **dispatch:** lower grants and network onto container worlds ([d45e15b](https://github.com/buchenberg/yaah/commit/d45e15b634b3f751522d27aa75db1b82186a338e))
* **dispatch:** lower grants and network onto container worlds ([1591527](https://github.com/buchenberg/yaah/commit/1591527cf0cdffa887de2a50131ed75ba1caa530))
* **grants:** world-relative read/write grants to multi-root confinement (yaah-ihfh.2) ([203decb](https://github.com/buchenberg/yaah/commit/203decb7549e5ac4a2ec0332b42a17e8750ff5b7))
* **jail:** enable macOS Seatbelt containment ([2b3c02e](https://github.com/buchenberg/yaah/commit/2b3c02eceb953c3425ccfb5217459394869d044a))
* **jail:** enable macOS Seatbelt containment ([99efb4a](https://github.com/buchenberg/yaah/commit/99efb4a67113e584850aa408ab9a2cb57f5ed5cf))
* kernel-first session deletion (retention wiring, yaah-1e6g) ([a4a9489](https://github.com/buchenberg/yaah/commit/a4a94899bc58984fb8a27736a74a367d945a92e3))
* kernel-first session deletion (retention wiring, yaah-1e6g) ([6e7df13](https://github.com/buchenberg/yaah/commit/6e7df1341c4c5649fb0af4288adbafb94acf66df))
* **memory:** keep one-shot recall when the store has something to recall ([c8a453a](https://github.com/buchenberg/yaah/commit/c8a453a26c0cc37e05b8b91bd116c3e389c4fd27))
* **memory:** keep one-shot recall when the store has something to recall ([101d889](https://github.com/buchenberg/yaah/commit/101d8898bfc75b90ef46f2947d8e9bf47ac28214))
* persist session mode across resume ([3aa3f01](https://github.com/buchenberg/yaah/commit/3aa3f0188419c2a5e7cd1327d8ef6ec80f22b60e))
* **proposal:** add conflict views and explicit three-way apply ([8c171df](https://github.com/buchenberg/yaah/commit/8c171dfda340fcfb8ed1aac110a68d30a5b161d5))
* **proposal:** add conflict views and explicit three-way apply ([bdbf2ce](https://github.com/buchenberg/yaah/commit/bdbf2ced7704c43d7e6c2622e156326fca06035f))
* **proposal:** add typed content-aware conflicts ([ac29b32](https://github.com/buchenberg/yaah/commit/ac29b32535a59016ce588c5041ad5e0ceb4448e8))
* **proposal:** add typed content-aware conflicts ([142b03b](https://github.com/buchenberg/yaah/commit/142b03b91800d01a6c6041f44ee9a06b8359f620))
* **proposal:** record review proposal and decision facts ([53407d7](https://github.com/buchenberg/yaah/commit/53407d780dac8d92533abbf153c88a1b4f79dda6))
* **proposal:** record review proposal and decision facts ([e27a157](https://github.com/buchenberg/yaah/commit/e27a1572b80830d5138ee7e575e140349e59fff2))
* **subagent:** dispatch worlds, world-relative grants, and the Shepherd parity ledger ([59373a2](https://github.com/buchenberg/yaah/commit/59373a2ab778d314bc96abaab05ffe9a68fd1758))
* **subagent:** dispatch-world ladder + parity ledger (yaah-ihfh) ([cd4b32c](https://github.com/buchenberg/yaah/commit/cd4b32cb8c4ffbf579dd3d4d5348ad5fe0533b33))
* symmetric mode directive + in-band mode switch notices ([b54d763](https://github.com/buchenberg/yaah/commit/b54d7635003e7a46f467ccaa8881f767633c780f))
* **trace:** record session content facts and rebuild transcripts ([1c035c2](https://github.com/buchenberg/yaah/commit/1c035c25095581e6a182909eb54c7ab96ad0d90a))
* **trace:** record session content facts and rebuild transcripts ([ba239f1](https://github.com/buchenberg/yaah/commit/ba239f11dcf57d12ac49ebcd5e8c5d87da3dd52b))
* **tui:** containment/paddock split with resolution and backend identity ([fe1bd72](https://github.com/buchenberg/yaah/commit/fe1bd7201c6ae1ae0811ad35fbeded5752d11f23))
* **tui:** containment/paddock split with resolution and backend identity ([#754](https://github.com/buchenberg/yaah/issues/754)) ([2661b7c](https://github.com/buchenberg/yaah/commit/2661b7c54ec08bf339cbba6403833ff71ab0f131))
* **tui:** info pane usage split and World dissolve (yaah-aq70) ([#745](https://github.com/buchenberg/yaah/issues/745)) ([5d7932e](https://github.com/buchenberg/yaah/commit/5d7932ea296c34daf9751bd14ac30806d7b4fb4d))
* **tui:** one-row spacer between the prompt echo and the conversation ([fb911cd](https://github.com/buchenberg/yaah/commit/fb911cda3e21ac20d4c20461b6ac88bd31201335))
* **tui:** sticky per-question headers, scroll-derived pin ([1e4c0f1](https://github.com/buchenberg/yaah/commit/1e4c0f1129dd79db8254ac9adf3432c7142a2585))
* **ui:** surface workspace and dispatch world in every UI ([5feda39](https://github.com/buchenberg/yaah/commit/5feda397f6e6c8072334f504c7528a28a692fe6f))
* **ui:** surface workspace and dispatch world in every UI ([ca3b3f1](https://github.com/buchenberg/yaah/commit/ca3b3f1cf68a10e68fd204e824943c68595ae8b5))
* widen plan mode to the inspection set (admit plan, git, staticcheck) ([1c9d138](https://github.com/buchenberg/yaah/commit/1c9d138cbe899c96c0a9ca03bdb14c76a0cc84c4))
* **workspace:** record accepted container changes as typed trace effects ([b93975c](https://github.com/buchenberg/yaah/commit/b93975cb2d4675f0e46445726bdbc1cfc3b8a0f1))
* **workspace:** record accepted container changes as typed trace effects ([5515fa4](https://github.com/buchenberg/yaah/commit/5515fa49b4881d95ca5d58b887ac64a43ea0fd3e))
* **workspace:** route the container lane through the goatherd sandbox seam ([3e9a7e9](https://github.com/buchenberg/yaah/commit/3e9a7e9a71ff376d8296b19bde1a0fc545078202))
* **workspace:** route the container lane through the goatherd sandbox seam ([afcbc94](https://github.com/buchenberg/yaah/commit/afcbc94eb2d96e0a09458e942d2d3152c481984d))


### Bug Fixes

* **acp:** address tier-3 review findings ([3bcded0](https://github.com/buchenberg/yaah/commit/3bcded07d56ac0853d0d872dea0267eb4aa689e0))
* **acp:** answer batches per request and harden fallback ids ([bfa4bcc](https://github.com/buchenberg/yaah/commit/bfa4bcc39cd7106d0721e70d2729b011c6145e62))
* **acp:** close remaining client workspace gaps ([ec52e67](https://github.com/buchenberg/yaah/commit/ec52e6798292d56f372e90365a84ea395361095f))
* **acp:** enforce plan mode at execution and harden modes ([69d6bf7](https://github.com/buchenberg/yaah/commit/69d6bf7fa9983e3fa20b46ae2d4d0f9d31e50eee))
* **acp:** harden client workspace bridge ([bae9cc8](https://github.com/buchenberg/yaah/commit/bae9cc863ddd7dcc9cafd5ccbb67fecf2355a409))
* **acp:** keep unwired list/delete method-not-found ([ebb734a](https://github.com/buchenberg/yaah/commit/ebb734abd2fd30da20127ecec5702afc1e0276dd))
* **acp:** use platform shell in late-terminal-create test ([e46953d](https://github.com/buchenberg/yaah/commit/e46953d986049a6f2022b67f13f31e0ed1f8df7a))
* address CI and review feedback ([901a71a](https://github.com/buchenberg/yaah/commit/901a71a498a2540c4cb18138f17385cbbee65045))
* address remaining review findings (persistence, no-op switch, sandbox order, parity) ([958beaf](https://github.com/buchenberg/yaah/commit/958beafd041b067fe982131734143d5399394841))
* **agent:** address review round 2 — skipped-method rendering, nil-resp guard, adaptive neutrality ([ecfcf07](https://github.com/buchenberg/yaah/commit/ecfcf077df471be3f312bdf3a0204a696cd68dfb))
* **agent:** arm stuck-child watchdog at world readiness, distinct startup verdict (yaah-95ri.2, yaah-95ri.3) ([df88db3](https://github.com/buchenberg/yaah/commit/df88db36a2972de3d7e97cd9e7ceb1e0e25db6ff))
* **agent:** close review findings on the stuck-child watchdog (yaah-95ri.2, yaah-95ri.3) ([692035d](https://github.com/buchenberg/yaah/commit/692035dee176eefe54c06b48653ff1742099b8af))
* **agent:** enforce every non-full tool level at dispatch ([bc4c54d](https://github.com/buchenberg/yaah/commit/bc4c54d4d59e02cb6c416eccc93972d3f2a7ff61))
* **agent:** persist swap state on the client; drop the dead signature predicate ([5f49b8d](https://github.com/buchenberg/yaah/commit/5f49b8dfe97ad16a33aaf5b6ad2fa68a82227abb))
* **agent:** preserve tail budget, cap excerpt args, un-divide raw gate ([a61eb14](https://github.com/buchenberg/yaah/commit/a61eb14554b7685f1d09e61fd8619e2a27dee97a))
* **agent:** repair the duplicated heartbeatInterval from the helper insertion ([49f81b3](https://github.com/buchenberg/yaah/commit/49f81b36c44c3116e2feb8e31b22fc1bc2b9e0e2))
* **agent:** review fixes — doc-comment attachment, signature-provenance doc, softened attribution ([2c376c6](https://github.com/buchenberg/yaah/commit/2c376c687a6b9059968b7197d194c5344f7bdd37))
* **agent:** review fixes — no summary install over unchanged history; length reject on chunk/merge paths ([6612d17](https://github.com/buchenberg/yaah/commit/6612d1763aa56cfa4f0b272e4223d045bda2adf7))
* **agent:** swap provenance on the credential-rotation path too; persistence test ([8b615c8](https://github.com/buchenberg/yaah/commit/8b615c84cfbe2996fbf4b86488f571465e80a546))
* **agent:** tune compaction semantic engine per 2026-11 audit ([7bbb604](https://github.com/buchenberg/yaah/commit/7bbb604aa77e06ff5f4db3d70bcad450f131d364))
* **bench:** accept goatherd runtime settlement schemas in verifiers ([af0d6c6](https://github.com/buchenberg/yaah/commit/af0d6c65d9aef15d7d8d2e31d364957a9214078e))
* **bench:** accept goatherd runtime settlement schemas in verifiers ([25d2ee9](https://github.com/buchenberg/yaah/commit/25d2ee966ae574939473a73a9671592272456540))
* **bench:** account OpenCode child tokens and null DB fields ([35a32c0](https://github.com/buchenberg/yaah/commit/35a32c007ff8ffe5176423eca6c16c568aac656a))
* **bench:** count stream child sessions and unknown steps accurately ([40b6347](https://github.com/buchenberg/yaah/commit/40b6347b77e83ecb19415c531c65db9750c76101))
* **bench:** disambiguate recovery sealed-output helper and harden worktree check ([92a1c8f](https://github.com/buchenberg/yaah/commit/92a1c8f8ecb84465ac371b45ecce3c3b388520ab))
* **bench:** harden metrics schema and update pricing ([cf5291b](https://github.com/buchenberg/yaah/commit/cf5291b03fb9e800237473cfbc89b2afbc537c27))
* **bench:** harden the deterministic mock provider ([36d51ef](https://github.com/buchenberg/yaah/commit/36d51ef462f9ecd78f221f1031e78e16e186c203))
* **bench:** keep child stream totals and distinguish unknown steps ([8a312fe](https://github.com/buchenberg/yaah/commit/8a312fe87e7bf6b66d10d56eb1a0fa8745dc9eb3))
* **bench:** keep DB-path unknown steps consistent with stream fallback ([02d1615](https://github.com/buchenberg/yaah/commit/02d1615fb00a5c28a3ed42fae5acc0a88971e135))
* **bench:** make OpenCode session DB authoritative ([6d5b0bb](https://github.com/buchenberg/yaah/commit/6d5b0bb49638ea6bc3ef7b245bc9efbfb9f7bdb2))
* **bench:** replace removed small_model key in bench configs ([#753](https://github.com/buchenberg/yaah/issues/753)) ([aa9c0aa](https://github.com/buchenberg/yaah/commit/aa9c0aa37d9f8038879bf8b61158c6336a1beec2))
* **bench:** separate mock validation from response building ([fe0a658](https://github.com/buchenberg/yaah/commit/fe0a65890124d1caad6ef3a7b45e1c4da9a9f6c9))
* **bench:** tolerate infinite JSON values and case-insensitive columns ([4918b65](https://github.com/buchenberg/yaah/commit/4918b65a13d974a6e145eef606967469e01ede6d))
* close plan-mode mutating escapes (review follow-ups) ([2e4e72f](https://github.com/buchenberg/yaah/commit/2e4e72f14f21960bbb66b5ccad28da750e31bf58))
* **conflict:** address evidence tracker review feedback ([a4ca629](https://github.com/buchenberg/yaah/commit/a4ca6296633a74168877f907b9802cb7f94d34bd))
* **conflict:** harden shell and snapshot evidence ([f0cc716](https://github.com/buchenberg/yaah/commit/f0cc71637e25c126bc226ac657377f71bd10c34e))
* **conflict:** join aggregation by parent session ([c156bf0](https://github.com/buchenberg/yaah/commit/c156bf084044fae55dd58c2e464474853d4fabaf))
* **conflict:** keep unknown snapshots as unverified evidence ([bfccb19](https://github.com/buchenberg/yaah/commit/bfccb1909d47e68c12302153618337ddf6f13637))
* **conflict:** map legacy trace owners to sessions ([2a4fe23](https://github.com/buchenberg/yaah/commit/2a4fe236dfa7ab244a0c7c862f82ff8491472c62))
* **conflict:** record evidence-backed execution conflicts ([b1435f0](https://github.com/buchenberg/yaah/commit/b1435f0d659ac362939dc5b9be60e9ac7436ae30))
* **conflict:** record evidence-backed execution conflicts ([c18e94c](https://github.com/buchenberg/yaah/commit/c18e94c8602d3d5cef6202a9f3451299655a2259))
* **conflict:** report unresolved trace owners honestly ([090d348](https://github.com/buchenberg/yaah/commit/090d348fd635b78252fbec6a99419ac09a42acc0))
* **conflict:** resolve aggregation owners and seal drift ([0f2b42e](https://github.com/buchenberg/yaah/commit/0f2b42e05b035f77bbfc73fe9a196dfd2253d03f))
* **conflict:** resolve relative state paths before URI escaping ([9a4320c](https://github.com/buchenberg/yaah/commit/9a4320cb6ae13f9f8e8d14ac9d6c4fcbb3d86b80))
* **conflict:** scope unresolved counts and escape state paths ([741adf3](https://github.com/buchenberg/yaah/commit/741adf3bc59289a1357d1499f689ffe4cbf3632b))
* **container-settlement:** basis-aware apply + doc accuracy ([9713706](https://github.com/buchenberg/yaah/commit/9713706198634443fce54fcec4e1055583d1f925))
* **container:** address review — pausing is live, role lanes, rehydrate warnings ([775fb31](https://github.com/buchenberg/yaah/commit/775fb3142b084b400b7f9cb2df374de461b34fd7))
* **container:** address snapshot seal review findings ([907d7cd](https://github.com/buchenberg/yaah/commit/907d7cdfd65d16a5884f3495fae1410ca220dbe5))
* **container:** bound the serialized capture release ([e9700de](https://github.com/buchenberg/yaah/commit/e9700deb8bd36d93b16a5cc67d11fbab6b44a145))
* **container:** keep snapshot review when directories change ([774aaa5](https://github.com/buchenberg/yaah/commit/774aaa5b6a4174a486b9c1cda329fc26f623d3db))
* **container:** make container-session sibling worlds reachable ([b91d39d](https://github.com/buchenberg/yaah/commit/b91d39d34f812c19fd19a6a57db82432315b350b))
* **container:** only degrade unavailable worlds; restore dispatch docs ([b587af6](https://github.com/buchenberg/yaah/commit/b587af687c58c4a958ac287cb00ee7de9a1fe0e1))
* **container:** policy fallback, synchronized capture, lane docs ([a4cbabb](https://github.com/buchenberg/yaah/commit/a4cbabba4a49c5ac87c2b156ed49ed631db66511))
* **container:** probe capture releasability before capturing ([ea603b6](https://github.com/buchenberg/yaah/commit/ea603b6851e513c70115c0e59a1737e4b471a060))
* **container:** require a releasable capture for isolated session backends ([848acdf](https://github.com/buchenberg/yaah/commit/848acdf14deef34245da9379856886c27faa7441))
* **container:** serialize capture release and join create failures ([f0b86f0](https://github.com/buchenberg/yaah/commit/f0b86f0eef84c4bc45fa2ef3fa5702c67d2b522e))
* **container:** session select releases capture; avoid chmod; worldinfo ([3b057c6](https://github.com/buchenberg/yaah/commit/3b057c6dd435ed1319e8bcebeb633ce3ed3b09f6))
* **control,acp:** chain the run context through every wait, deny on cancel ([c9023a9](https://github.com/buchenberg/yaah/commit/c9023a91c882a04703083fd7bdc588fff41c3393))
* **control:** bind prompt teardown at send, honor a raced answer ([b8f1539](https://github.com/buchenberg/yaah/commit/b8f1539560d4399d2f6ee9777ad4091cb36872b5))
* **control:** chain the run context into the approval and question waits ([46837a1](https://github.com/buchenberg/yaah/commit/46837a1d508463425a7f774ce7ad89e636280820))
* **control:** chain the run context into the approval and question waits ([4666f32](https://github.com/buchenberg/yaah/commit/4666f324c9a805e14395d84d7331c6d128bf9efe))
* **control:** give the TUI surface its own short delivery bound ([967a548](https://github.com/buchenberg/yaah/commit/967a5481eaac1ef6b6c63ad530a7b26910a0c459))
* discover nested worktree roots in one ripgrep pass ([6eb3f5b](https://github.com/buchenberg/yaah/commit/6eb3f5b4e8d36db8ef655b57c73c7bb8ca8299ca))
* dispatch friction P1s — watchdog arming, startup verdict, availability single-source (yaah-voz1, yaah-95ri.2, yaah-95ri.3) ([2c700ab](https://github.com/buchenberg/yaah/commit/2c700aba64a650a51887c0a36ea22910ebc7154f))
* **dispatch-world:** gate proposal containers and refuse restrictive egress ([72f595d](https://github.com/buchenberg/yaah/commit/72f595d8a2162c668ba0f87ff9700921dc227b6c))
* **dispatch-world:** platform-honest egress test; tidy git_delta comments ([832641a](https://github.com/buchenberg/yaah/commit/832641a9d1a11b1fef06a3dd1d873d3a18a67ab0))
* **dispatch-world:** review fixes — grants honesty, hint path, doctor ([51875a0](https://github.com/buchenberg/yaah/commit/51875a07d92621df8740cb93c7482accb6df739f))
* **dispatch:** close container authority review gaps ([291822e](https://github.com/buchenberg/yaah/commit/291822e97a5d4f7f652ba405e9c558e204bb644d))
* **dispatch:** enforce the documented authority invariants ([a9b4abe](https://github.com/buchenberg/yaah/commit/a9b4abe0d80fc73ff533dbcca96a91b7ee1c8591))
* **dispatch:** reap stale dispatch scopes, cap active dispatches (yaah-95ri.4) ([6176686](https://github.com/buchenberg/yaah/commit/6176686cfcbd9315b52c03a870a084762b6598ae))
* **dispatch:** reap stale dispatch scopes, cap active dispatches (yaah-95ri.4) ([d0cff89](https://github.com/buchenberg/yaah/commit/d0cff89086bb14a4d72027536592a7df13c01004))
* **dispatch:** review fixes — in-flight entries keyed in kernel scope-ID form, worktree-lane mark balanced on every return path ([6c6fcb2](https://github.com/buchenberg/yaah/commit/6c6fcb2c097f4f32afff1a6c46fd4831894b83f8))
* **dispatch:** review fixes for the scope-leak work (yaah-95ri.6) ([e56edea](https://github.com/buchenberg/yaah/commit/e56edeae5edb1a798fcd88a215d0874677d850c8))
* **dispatch:** review fixes for the scope-leak work (yaah-95ri.6) ([3d01e1b](https://github.com/buchenberg/yaah/commit/3d01e1ba399099e189ad4befb22c3ed1588146e4))
* distinguish submodules, handle POSIX root, fail open to native ([bfb41db](https://github.com/buchenberg/yaah/commit/bfb41db9760fb00ece73d42a7bdb767c6a603737))
* **doctor:** load the role registry before per-role world checks ([f0538c6](https://github.com/buchenberg/yaah/commit/f0538c609cf6244989d07be1df3cfdbc9e396659))
* **doctor:** resolve proposal overrides in container sessions; guard session release ([56b8b05](https://github.com/buchenberg/yaah/commit/56b8b05ab6fc5df8e1705be38894f9aed2e4aa0f))
* drop the unused legacy through-cap constant (staticcheck U1000) ([dd0bfc1](https://github.com/buchenberg/yaah/commit/dd0bfc1afc383ac753a91c016e41bb16e7a60e6a))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([5f89845](https://github.com/buchenberg/yaah/commit/5f89845429134c9d0b11fab7b91317da116634ee))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([85a3ef9](https://github.com/buchenberg/yaah/commit/85a3ef97fb358a787d75a0c370ebd083b138f115))
* **errorclassify:** accurate advice for thinking-replay on swapped-in providers (yaah-31j) ([49f5482](https://github.com/buchenberg/yaah/commit/49f5482b9a5dbce5aa77141fcf5aa0471016bfe0))
* **errorclassify:** accurate advice for thinking-replay on swapped-in providers (yaah-31j) ([10b7cc8](https://github.com/buchenberg/yaah/commit/10b7cc894907d4b81a68cb2753d59cc1de27db6d))
* **errorclassify:** discriminate the replay cases by swap state, not signatures ([41f7dfa](https://github.com/buchenberg/yaah/commit/41f7dfa76ce02a408f8604458d282b1ed3b33f7b))
* **errorclassify:** drop yields to overflow remedies on status 0 too ([1fc81c4](https://github.com/buchenberg/yaah/commit/1fc81c45c2549f1389f70116d66bbffe4091bd06))
* **errorclassify:** scope the overflow yield to 400 only ([c7a7422](https://github.com/buchenberg/yaah/commit/c7a74228d25ee35e66997f0bf051e62590795362))
* **errorclassify:** strip response_format on 422 extra_forbidden rejections (yaah-n7k) ([6529b89](https://github.com/buchenberg/yaah/commit/6529b8994375b34eb64c806a03bc09e52ab68477))
* **errorclassify:** strip response_format on 422 extra_forbidden rejections (yaah-n7k) ([2271b01](https://github.com/buchenberg/yaah/commit/2271b016d87f7e078d41efb12f7ebd2212799ca5))
* **errorclassify:** tighten response_format patterns per review ([1299c2e](https://github.com/buchenberg/yaah/commit/1299c2ecc3f6634522997e9c19344bf0ece379dc))
* fail open for relocated git dirs ([155b3ff](https://github.com/buchenberg/yaah/commit/155b3ff732483ab0ac785530e9a757980fa581c9))
* filter nested-worktree ripgrep results ([2577e7c](https://github.com/buchenberg/yaah/commit/2577e7c6f7d3f51d0dc5e07a61f1b7624f85f7c0))
* **git-delta:** review fixes — backend precondition, Paths contract ([14620dc](https://github.com/buchenberg/yaah/commit/14620dc0e89cf3a2dff7bf52859b374a451e1afd))
* **git-delta:** Windows — fsync needs a writable handle; modes are a no-op ([618a3b2](https://github.com/buchenberg/yaah/commit/618a3b276d8c157fe66c178a83e497a64d6f533b))
* **grants:** review fixes — all-readonly means nothing writable ([dae97bb](https://github.com/buchenberg/yaah/commit/dae97bbd86d78ab0e34dfd1194d92948ceb7a74a))
* handle relocated git dir and .git-suffixed worktree ids ([0ba51ba](https://github.com/buchenberg/yaah/commit/0ba51ba005b415ef9cc2ece9fc0cc6c39c5f5433))
* informative pruning, search skips, actionable write refusals ([e8b4815](https://github.com/buchenberg/yaah/commit/e8b48151b5da3c7ed106790dce6461a3d08e6141))
* informative pruning, search skips, actionable write refusals ([e311ff5](https://github.com/buchenberg/yaah/commit/e311ff5c0f6c6737163e59ce0cac81bf0aac3232))
* locate gitdir admin dir under the .git component ([a8256a6](https://github.com/buchenberg/yaah/commit/a8256a6f58356b3ee169af34f79f3a262e54d50f))
* **memory:** count messages, not session rows, and stop asserting a reason ([26f8a72](https://github.com/buchenberg/yaah/commit/26f8a72de24322b88219d965bfdb999f62aa674f))
* **models:** end the warm loop on a settled retry, and run it for the web too ([6840f71](https://github.com/buchenberg/yaah/commit/6840f718f820ef87be7bac20d5cb7b1643bdd3bf))
* parse gitdir component instead of substring match ([3ff6e49](https://github.com/buchenberg/yaah/commit/3ff6e499ba9df2bb9110c23172fdb6f5a8694917))
* **pipeline:** catch paraphrased intent loops before the acting turn ([#749](https://github.com/buchenberg/yaah/issues/749)) ([3c56e28](https://github.com/buchenberg/yaah/commit/3c56e288a5a8e45c49cc1469888e3fb02d2ef3f9))
* **plan:** close the argument-position escapes left by [#732](https://github.com/buchenberg/yaah/issues/732) ([b485984](https://github.com/buchenberg/yaah/commit/b485984afef7a42a64572ac270030278a72b0947))
* **plan:** close the argument-position escapes left by [#732](https://github.com/buchenberg/yaah/issues/732) ([7b23784](https://github.com/buchenberg/yaah/commit/7b2378432fa4f816d06852ff84abcb5c86baba7b))
* **plan:** stop --sort/--format/--ignore-case passing as listings ([e7b5478](https://github.com/buchenberg/yaah/commit/e7b547844b6b4932e6d1a6c16807c2e9de731547))
* **prompts:** stop hard-naming go_outline in the batching rule ([0abaf09](https://github.com/buchenberg/yaah/commit/0abaf09018f263f51c8b9530fc507635a5c5607e))
* **proposal:** address conflict review feedback ([efc4e79](https://github.com/buchenberg/yaah/commit/efc4e793c701995a80a68bf9cfe54fb4ea864b4a))
* **proposal:** align conflict resolution edge handling ([e3efa45](https://github.com/buchenberg/yaah/commit/e3efa45305396a2b2e6ba84c5f005d92530fd715))
* **proposal:** bound and preserve conflict inspection ([3973c47](https://github.com/buchenberg/yaah/commit/3973c4757997f0a402156b0e9ae038bbc134478b))
* **proposal:** drain the seal-failure decision and bound its reason ([7f321cb](https://github.com/buchenberg/yaah/commit/7f321cb4903f0ebb9b82540bd0d2864fe21e0ddf))
* **proposal:** harden conflict envelope handling ([e4bad6f](https://github.com/buchenberg/yaah/commit/e4bad6f5752ce314390d3c69ceee2bd14e461615))
* **proposal:** harden conflict resolution review findings ([2c0931b](https://github.com/buchenberg/yaah/commit/2c0931b946fc29ddaf0d1144e67995b9cc9778b7))
* **proposal:** join the review pair on seal failure and preserve caveats ([797cde3](https://github.com/buchenberg/yaah/commit/797cde3f03040407f0f3db62dedfa1181e68635f))
* **proposal:** surface path overlaps and parent drift ([8a90466](https://github.com/buchenberg/yaah/commit/8a90466fb4c46c86e98ed1da5212b502058a46ae))
* **proposal:** surface path overlaps and parent drift ([88fdd07](https://github.com/buchenberg/yaah/commit/88fdd076c24a767bdd86cf88809bd12b1cc5dbc9))
* **proposal:** tighten conflict resolution edges ([aba4628](https://github.com/buchenberg/yaah/commit/aba4628cfa9e6222b08ca0b859a10d48c7bddb76))
* **providers:** accept signature-only 400s as replay rejections ([1d07fd3](https://github.com/buchenberg/yaah/commit/1d07fd39731cf7e26958f9ec4dfe2f4c40ed72f6))
* **providers:** replay unsigned thinking as a thinking block, not text ([c82c3d2](https://github.com/buchenberg/yaah/commit/c82c3d20c5adf2638ff898d3451742eccb6c3ac5))
* **providers:** require invalid_request_error for signature-only fallbacks ([adfb819](https://github.com/buchenberg/yaah/commit/adfb8197514917c6b00908486977e1ead455e80e))
* **providers:** stop sending cache_control to providers that reject it ([5a44d54](https://github.com/buchenberg/yaah/commit/5a44d54349bd526742293d0dbc91322f423af583))
* **providers:** stop sending cache_control to providers that reject it ([5b96626](https://github.com/buchenberg/yaah/commit/5b96626f6d98b63eecbb47ca79ed60b410c0054f))
* **providers:** strip reasoning_content on 422 extra_forbidden ([#747](https://github.com/buchenberg/yaah/issues/747)) ([3927cc5](https://github.com/buchenberg/yaah/commit/3927cc516ca98dbc901f133f9ab022302b640814))
* **providers:** tighten the replay-rejection match to replayed thinking ([d4fc745](https://github.com/buchenberg/yaah/commit/d4fc745da1c09c167de0d95026d41f6f429b484a))
* **providers:** treat code-less signature 400s as replay rejections ([7f0841f](https://github.com/buchenberg/yaah/commit/7f0841fe7389a9dc4c336bbcb198cb2304313b99))
* reject submodule gitdirs whose path contains worktrees ([f9323ef](https://github.com/buchenberg/yaah/commit/f9323ef0e91821e4174beb4b6ba30a675d65b0b8))
* **resume:** restore persisted token usage across sessions ([#750](https://github.com/buchenberg/yaah/issues/750)) ([dc7f872](https://github.com/buchenberg/yaah/commit/dc7f8724b50351cf907e4ee6cf9e74691360e4b5))
* review round 2 on retention wiring (yaah-1e6g) ([39ded62](https://github.com/buchenberg/yaah/commit/39ded622ff66a8bbc2f7a4751d0b08a7b9e78437))
* round-3 review findings (sweep guard, unknown-id normalization) ([02c0b13](https://github.com/buchenberg/yaah/commit/02c0b138ed02e267295f09483f6f9fcb910c7a70))
* **runner:** give each dispatch a unique sub-agent scope key ([9d1f870](https://github.com/buchenberg/yaah/commit/9d1f870fb9f1201efd870123ed49cacdf1ccc12f))
* **runner:** give each dispatch a unique sub-agent scope key ([e5ff754](https://github.com/buchenberg/yaah/commit/e5ff754f10af7dc0454bd6b76c097009c4817fc0))
* **runner:** key dispatch scopes by crypto/rand, not the clock ([6437ad7](https://github.com/buchenberg/yaah/commit/6437ad7028be0256f7ecfb06e36e856939be5c18))
* **sandboxfake:** drop the stale relPath doc paragraph ([87c96c0](https://github.com/buchenberg/yaah/commit/87c96c01b06da45df4465954c911fb11cb8daa24))
* **sandboxfake:** enforce the workspace root boundary in relPath ([b57508b](https://github.com/buchenberg/yaah/commit/b57508b8dcb05f08a1a30c35fc4ba416185bd770))
* **sandboxfake:** enforce the workspace root boundary in relPath ([2b4a472](https://github.com/buchenberg/yaah/commit/2b4a4726c958e687a5fa6bd3c8e26fd9442ed2c8))
* **sandbox:** omit host-network tools in container dispatches ([1372ae9](https://github.com/buchenberg/yaah/commit/1372ae9165a4226cfb68f8b02aab20dd02ffe4f2))
* **sandbox:** omit host-network tools in container dispatches ([87d4acd](https://github.com/buchenberg/yaah/commit/87d4acde50efe5d75a17c70c94ad1fa356f18f21))
* **serve:** gate headless prompts and refuse mid-turn compaction ([c5e154a](https://github.com/buchenberg/yaah/commit/c5e154a7bc6f28740829b71443426b8e0f0d39b3))
* **tools:** address review findings on the containment downgrade ([8f93a9c](https://github.com/buchenberg/yaah/commit/8f93a9c01cb7379e58f3deb42b3381eb9f6aff36))
* **tools:** derive the memory-prompt gate from the registry, not intent ([258d5ad](https://github.com/buchenberg/yaah/commit/258d5ad03f28b92896b1726cebb3337de004917e))
* **tools:** drop the append loop staticcheck flagged in the memory gate ([8098589](https://github.com/buchenberg/yaah/commit/809858974203d45bfcf401cc6fdaf799808899da))
* **tools:** let containment:auto degrade when the jail probe fails (yaah-1tkp.2) ([41924ff](https://github.com/buchenberg/yaah/commit/41924ff4746513b9c153fd19acdf7cb48a9a2a6a))
* **tools:** let containment:auto degrade when the jail probe fails (yaah-1tkp.2) ([f66c0d5](https://github.com/buchenberg/yaah/commit/f66c0d5c9b646780a26e1f7a50cb9a56e000be08))
* **tools:** stop re-attempting confinement once a downgrade is recorded ([de2d9f8](https://github.com/buchenberg/yaah/commit/de2d9f80de06e83c7afecdcd90125869f335294e))
* **tools:** stop treating --abbrev as a value flag for branch ([ce83abe](https://github.com/buchenberg/yaah/commit/ce83abe37ee1858f48781fd94f8aea0e6dd47dea))
* **trace:** drop unused tool-name helper (staticcheck U1000) ([9b5b282](https://github.com/buchenberg/yaah/commit/9b5b282fc16683e57460e9ff31bf6eee668df913))
* **trace:** match advertised cwd and runtime containment class ([d90217d](https://github.com/buchenberg/yaah/commit/d90217debfc9f1464f70bc10a0e809471968e4bc))
* **trace:** wire orchestrator store and address review findings ([f705320](https://github.com/buchenberg/yaah/commit/f705320a1b40daa6cb9912497db8015141d83a6b))
* **tui:** pin reconciliation deadlocked the app inside the draw ([6e278a7](https://github.com/buchenberg/yaah/commit/6e278a7fa630c4c62aa6799cc48bafe5fda7708e))
* **tui:** response separator collapse + spacer + sticky per-question headers ([06b3358](https://github.com/buchenberg/yaah/commit/06b3358bf38d22c7a603534f6a2bed99648579e6))
* **tui:** serialize compaction with runs and reconcile the persist cursor ([d00a701](https://github.com/buchenberg/yaah/commit/d00a701e03fda0f34eaed728a3c865289ec3c9de))
* **tui:** serialize prompt runs so a mid-turn Enter cannot fork session history ([3d17696](https://github.com/buchenberg/yaah/commit/3d176960b195ed1feeb31991a4ffb83d2aaf3920))
* **tui:** serialize prompt runs to stop concurrent-run history loss ([df9743d](https://github.com/buchenberg/yaah/commit/df9743d097a2d551e56701b120c77283f8066eaa))
* **tui:** stop response chunks from collapsing their blank separator line ([7d02046](https://github.com/buchenberg/yaah/commit/7d02046053bdfb5950ab7b644c7dfb89207c10dd))
* **ui:** address PR review — background world seeding, report-lane fidelity ([82fea96](https://github.com/buchenberg/yaah/commit/82fea969ad1a942d5a2e0d0b314e061097f9f883))
* **ui:** render session mode and correct config-option docs ([4304f7d](https://github.com/buchenberg/yaah/commit/4304f7d74c998e479b9a56310dc5497ac08eff7e))
* **update:** age-gate swap-script cleanup and report pending state only when acting ([ad95d12](https://github.com/buchenberg/yaah/commit/ad95d12bc4950792c3db08a5619ad36cecd55bba))
* **update:** derive the script lifetime constants and keep the offline pending signal ([c673621](https://github.com/buchenberg/yaah/commit/c67362184c5e455af1f84be0b48fd4b8d36dc5da))
* **update:** retry the Windows swap and report the real outcome ([1c84fd3](https://github.com/buchenberg/yaah/commit/1c84fd3a39fb12bc09c4e20cdc4ae2af64e95878))
* **update:** retry the Windows swap and report the real outcome ([3120aa7](https://github.com/buchenberg/yaah/commit/3120aa7ad7a87aa8ccee8c931661795c2707f653))
* **update:** share install-dir resolution, serialize swap scripts, cover the script in CI ([34a97e3](https://github.com/buchenberg/yaah/commit/34a97e359c2fb5dd7f6650a5b689521a602ea2bc))
* **web:** keep the dispatch world on the start frame only ([42873d2](https://github.com/buchenberg/yaah/commit/42873d2b739bb03c0f1b6af25a6e9f7887eb145a))
* **workspace:** make the config-passthrough test platform-independent ([79904da](https://github.com/buchenberg/yaah/commit/79904dabc1681d11ea680f52f8516e637ecf873c))
* **workspace:** mode changes made in a container session survive accept ([e998e9b](https://github.com/buchenberg/yaah/commit/e998e9b39e56ce6a18a9d9e2b193f97f00d97515))
* **workspace:** never impose a guessed mode on the host during apply-out ([9782c0d](https://github.com/buchenberg/yaah/commit/9782c0d46d97c7e31b2ecc52a64009f162460f7c))
* **workspace:** respect .gitignore in the container copy-in (yaah-f19x) ([ea73521](https://github.com/buchenberg/yaah/commit/ea735214f9905c4de1cd2af5745d4c8d3472c225))
* **workspace:** respect .gitignore in the container copy-in (yaah-f19x) ([343c7e5](https://github.com/buchenberg/yaah/commit/343c7e5905d92f10afe9622913048f715f776355))
* **workspace:** review fixes — consume the approval, lock the sink, sharpen two tests ([670a418](https://github.com/buchenberg/yaah/commit/670a4185db8b873ddf02ba04092d7776a4a267ae))
* **workspace:** review fixes — say "unknown" not "0", and make the sink lock real ([6b6725a](https://github.com/buchenberg/yaah/commit/6b6725a3e5ec2278de0dc9c906f98646c92073b4))
* **worldinfo:** single jail probe per Derive, paddock wording for nil backend ([82ab0b6](https://github.com/buchenberg/yaah/commit/82ab0b671fa26a60a5041e01beff4a5e0aa6d928))
* **worldinfo:** single-source the dispatch-world availability policy (yaah-voz1) ([6374dd6](https://github.com/buchenberg/yaah/commit/6374dd60144347bb1233854090654f9f372eee33))


### Performance Improvements

* **tools:** gate unusable tools out of the main-session registry ([3024033](https://github.com/buchenberg/yaah/commit/30240331ab09207ef8a1d6b13cfc3e9e935dc908))
* **tools:** gate unusable tools out of the main-session registry ([b0bc407](https://github.com/buchenberg/yaah/commit/b0bc407d9951a0f91f42b2953dc88500778f80d9))


### Code Refactoring

* **acp:** drop the legacy modes field ([c5e0554](https://github.com/buchenberg/yaah/commit/c5e0554b3ccef903d2b57982d2a44a4443d921dd))
* **control:** one shared control-plane bridge for question/approval/model-catalog ([ce6675d](https://github.com/buchenberg/yaah/commit/ce6675d8eb382aa82bc51975e9dcfdeee50026f1))
* **control:** one shared control-plane bridge for question/approval/model-catalog ([cb1d28a](https://github.com/buchenberg/yaah/commit/cb1d28ae9a2c691504c1f4622b3cec7a6c4ea404))
* decompose newAgentSessionWithOptions into staged constructors ([68ff4bb](https://github.com/buchenberg/yaah/commit/68ff4bb9044e5f0642ecffb26f14aaf8a7976b12))


### Documentation

* **acp:** keep moved function comments with their functions ([1950d74](https://github.com/buchenberg/yaah/commit/1950d7488436d064751b494fab70d71958f2b29b))
* **acp:** remove stale modes references ([34c3a3b](https://github.com/buchenberg/yaah/commit/34c3a3ba903257311a5d74dcb4b1d40eb81b06eb))
* architecture audit 2026-11 (yaah, goatherd-runtime, kernel, croft) ([80dd779](https://github.com/buchenberg/yaah/commit/80dd779fe076e6e5bfdc1806ad89bf3622b91082))
* **bench:** fix cross-references and a two-run citation ([6d36d30](https://github.com/buchenberg/yaah/commit/6d36d3094f03a732455db50ef3e99552b5707515))
* **bench:** name the commit the gated runs actually reproduce from ([8e7b4a4](https://github.com/buchenberg/yaah/commit/8e7b4a42fce2f356612be4c446278c4c01780385))
* **bench:** one results table, with the narrative moved to HISTORY ([fad7271](https://github.com/buchenberg/yaah/commit/fad7271906d2671f287f900b8f8d740fa195969a))
* **bench:** record 2026-11-04 three-way rows (yaah a61eb145 / hermes / opencode) ([30230b5](https://github.com/buchenberg/yaah/commit/30230b5a9ab7d02437a7f4c4dbba9e172100cd2c))
* clarify the three-way output note ([acd539e](https://github.com/buchenberg/yaah/commit/acd539e6bd8a5c88987b311f63e8ca058cf4203c))
* **conflict:** decline preventive path claims for now ([73f53c3](https://github.com/buchenberg/yaah/commit/73f53c32829f53004236b16d9ccc41028c91bda1))
* **conflict:** decline preventive path claims for now ([c692809](https://github.com/buchenberg/yaah/commit/c692809f7deeb8978904b704bce34e7316aca038))
* **conflict:** schedule conflict aggregation before prevention ([e2d0fd1](https://github.com/buchenberg/yaah/commit/e2d0fd1e10fbd7882288f4128b8876123277c0be))
* describe container-lane tool omission and pin sandbox mode ([673187d](https://github.com/buchenberg/yaah/commit/673187d9da04b8dde2497b80ae4d7e8c90c7be41))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([72c2486](https://github.com/buchenberg/yaah/commit/72c2486aed7d6fad084ea3cef6bbce5ec5ca1dec))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([2120b08](https://github.com/buchenberg/yaah/commit/2120b0806e8140836fc2a63bccb7a6b5c1397115))
* keep three-way output columns comparable ([06f73d5](https://github.com/buchenberg/yaah/commit/06f73d570113848a3fe4c715c4309bd81772cca9))
* **parity:** GitDelta design and D11 for container settlement ([a881f04](https://github.com/buchenberg/yaah/commit/a881f042acda32f194c52a42d443a9e233911ac5))
* **parity:** pins for croft-dlb; the blocker is settlement wiring ([97282e5](https://github.com/buchenberg/yaah/commit/97282e55008a7aefbf74ce1a8fe1e619d910ae28))
* **parity:** publish the full Shepherd scorecard and owner map ([440b8e1](https://github.com/buchenberg/yaah/commit/440b8e1805acc83789814ee7f1eb0006df2a3964))
* **parity:** publish the full Shepherd scorecard and owner map ([944b155](https://github.com/buchenberg/yaah/commit/944b155ac0ee1f472b4272d12f01aca7ec96023a))
* **parity:** tighten the scorecard guard and record the mode decision ([a8a1abd](https://github.com/buchenberg/yaah/commit/a8a1abdeed792ec41c7f2485b35e73b572b115c5))
* **plans:** track plan/build-mode clarity and infopane restructure plans ([1e59d5b](https://github.com/buchenberg/yaah/commit/1e59d5b3464f05a0ba21cc3077c6e8a4f8d89a8f))
* **prompts:** align container-lane and supervisor guidance ([871b229](https://github.com/buchenberg/yaah/commit/871b229ba8f6d61c3be11ccefae5c368869cb8cf))
* **prompts:** align container-lane and supervisor guidance ([75891ec](https://github.com/buchenberg/yaah/commit/75891ec0ec1bdf104393e9e57d31633f89a3e774))
* **prompts:** condition apply_out guidance on tool availability ([1e04180](https://github.com/buchenberg/yaah/commit/1e04180ebe08d19c055d1099910871dbf40c8976))
* **prompts:** tighten envelope provenance and lane wording ([2050688](https://github.com/buchenberg/yaah/commit/2050688275c4f0b8221469a530e7fcce1632b4fb))
* **proposal:** align duplicate comments with emitted view ([2a7297c](https://github.com/buchenberg/yaah/commit/2a7297cf4311ccfa5a3713ff9577274dfd99abbb))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([9ab910f](https://github.com/buchenberg/yaah/commit/9ab910f6715ec0ed800f6475b3d1e23ca67fae13))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([95a4fcb](https://github.com/buchenberg/yaah/commit/95a4fcb35b63a02e8b7a5ecfae9675487fdf3275))
* reconcile documentation drift and add inventory gates ([c3153ab](https://github.com/buchenberg/yaah/commit/c3153ab92d0fb39a245a2caf7710058a62a85ec8))
* reconcile documentation drift and add inventory gates ([a7f8d11](https://github.com/buchenberg/yaah/commit/a7f8d1192f30230588d79df3573e8eea5f7f418c))
* record evidence-guard live recapture and threshold evidence ([8eb063f](https://github.com/buchenberg/yaah/commit/8eb063ff5d805dd18a5fdea3836becceb6569941))
* record evidence-guard live recapture and threshold evidence ([0fca251](https://github.com/buchenberg/yaah/commit/0fca2517e3b66e1af30e25b186e4b31810af2e4a))
* **storage:** include refusal and clarify argument caps ([eb6e74a](https://github.com/buchenberg/yaah/commit/eb6e74af53e3069318771937a140b12a1b241809))
* **storage:** record the state.db/trace.db two-tier contract ([1229278](https://github.com/buchenberg/yaah/commit/1229278d87f6459b9f8aa9e76392394aceac99c5))
* **storage:** record the state.db/trace.db two-tier contract ([82bf9a3](https://github.com/buchenberg/yaah/commit/82bf9a3889416bd938386c80fda7654a0a992048))
* sweep stale gitsandbox references after the wrapper retirement ([ead34c2](https://github.com/buchenberg/yaah/commit/ead34c233a8040cb64240442ec68e31b7521bf49))
* sweep stale gitsandbox references after the wrapper retirement (yaah-bp4 closed) ([631b8e0](https://github.com/buchenberg/yaah/commit/631b8e0b229251ffd8aa03d81d2b6f94a00dfe2f))
* **test:** review fixes — WithWritableRoots semantics, assert refusal ([c438050](https://github.com/buchenberg/yaah/commit/c4380505f37d83204fd646f40f476d6e3186b42c))
* **tools:** correct the downgrade short-circuit rationale and test placement ([4d5e686](https://github.com/buchenberg/yaah/commit/4d5e6868e3de05042882de0a001eda50a61b148c))
* **trace:** put helper comments on the right functions ([3a14ee7](https://github.com/buchenberg/yaah/commit/3a14ee7c86451de1d2a8559989523095f91afc43))
* track completed plan docs + 2026-11 architecture audit ([72832cf](https://github.com/buchenberg/yaah/commit/72832cfae3858fdb38a734df165bb7fb24512bfc))


### Tests

* **acp:** add direct unit coverage and split the server ([7a69a0f](https://github.com/buchenberg/yaah/commit/7a69a0fb406002eae99f17aa84e00e39e66fb123))
* **acp:** add direct unit coverage and split the server ([2b41d57](https://github.com/buchenberg/yaah/commit/2b41d57e9e4ee41538ab82627f02b9411c17f995))
* **acp:** canonicalize temporary workspace paths ([bf56864](https://github.com/buchenberg/yaah/commit/bf568641c33f472dd0a147a662801ae35555e048))
* **acp:** cover batch dispatch and document availability errors ([8336011](https://github.com/buchenberg/yaah/commit/83360119206fa597a584d8d1cec72f4587f20f7a))
* **acp:** cover the elicitation context preference ([89174eb](https://github.com/buchenberg/yaah/commit/89174ebaf36485e4e31753a28dfe0978f6bc1803))
* **acp:** pin the nil-caller-context fallback with a turn cancel ([218f208](https://github.com/buchenberg/yaah/commit/218f2080b89dfd1b2b07deae0d694ee57a3b248d))
* **acp:** remove obsolete single-message batch assertion ([edddabc](https://github.com/buchenberg/yaah/commit/edddabcbd1b323212499a2a063d1d6b5a0a6b82a))
* **agent:** cover the credential-rotation swap path for persisted attribution ([17f411c](https://github.com/buchenberg/yaah/commit/17f411c319f24f8913e52b798f8e9521b962c6c8))
* **agent:** make the rotation fixture's 401 typed ([c4a6fd3](https://github.com/buchenberg/yaah/commit/c4a6fd3cedd5750640ce4b488cab4b8b2a36e276))
* **agent:** separate sub-agent tool-level gate coverage ([ab4110d](https://github.com/buchenberg/yaah/commit/ab4110dc9a3605d00c9abb8677c716bd8c3a614e))
* **conflict:** cover relative state paths ([fb407d2](https://github.com/buchenberg/yaah/commit/fb407d20d608f05f9aba8c61709cc99f53e594f8))
* **container:** assert dispatch teardown in the live lane ([e5e01a8](https://github.com/buchenberg/yaah/commit/e5e01a8eff740d24ef9bab2cf69aec24afbe8a6e))
* **container:** drop the unreachable warning assertion ([f437e8f](https://github.com/buchenberg/yaah/commit/f437e8f46dbd9df1f5707d7011f6791b6595ce17))
* **container:** live dispatch-container proposal lane ([f950681](https://github.com/buchenberg/yaah/commit/f950681089f71befec8914c8b4fc21a0101785ea))
* **container:** live dispatch-container proposal lane ([ad1c2f7](https://github.com/buchenberg/yaah/commit/ad1c2f78a8034ddfc99c3f37ac7d6b83a9b7f378))
* **dispatch:** fail the live shaped case on teardown caveats ([e396bc4](https://github.com/buchenberg/yaah/commit/e396bc4e82243738b06682024267f1f86c0e993a))
* **docs:** avoid deprecated parser.ParseDir ([d4ae67c](https://github.com/buchenberg/yaah/commit/d4ae67c10f2396a4b4e5bebfdd237502aa81eccc))
* **docs:** gate result-envelope field disclosure ([9d2df35](https://github.com/buchenberg/yaah/commit/9d2df35bb76cb7fcc8ee08095002372d6e0ec4fd))
* **docs:** gate result-envelope field disclosure ([8c78cb2](https://github.com/buchenberg/yaah/commit/8c78cb22d40cc30d4b5ba08f3faa5a0c1b95a22d))
* **docs:** harden inventory gates against formatting and local dirs ([68ad1f0](https://github.com/buchenberg/yaah/commit/68ad1f02b5b642602652da38152aa3b2220a310f))
* **docs:** honor build constraints in envelope discovery ([5296cc8](https://github.com/buchenberg/yaah/commit/5296cc8d490aa681f07a0410935bb6fbdfd93208))
* **docs:** keep result-envelope registry explicit ([a089c07](https://github.com/buchenberg/yaah/commit/a089c07f1d418511539c2bee99fde78b3770bd34))
* **docs:** keep the deferral walk root traversable ([e9feb38](https://github.com/buchenberg/yaah/commit/e9feb3865139e57fb31574b1845c81ba82d2a910))
* **docs:** name result envelopes by convention ([ee92a19](https://github.com/buchenberg/yaah/commit/ee92a19466078e7b7b66c4026b01559bc794f777))
* **docs:** require code-formatted fields and cover new envelope types ([2c24af4](https://github.com/buchenberg/yaah/commit/2c24af4858778ece07cea425e5e46de7de4ed9f9))
* **docs:** restore envelope registry completeness guard ([e8ed56c](https://github.com/buchenberg/yaah/commit/e8ed56cca57754e3af94ba8144804b2695b5cb33))
* **docs:** scan every production envelope regardless of build tags ([f6a9a55](https://github.com/buchenberg/yaah/commit/f6a9a559e1886deb10e0a7c82d3f9b80f2d4c0f9))
* **docs:** scope envelope discovery to tagged production types ([3772a91](https://github.com/buchenberg/yaah/commit/3772a9146296007ab68c849198ca603a22373271))
* **errorclassify:** assert the swap attribution in the foreign-history case ([e57e67c](https://github.com/buchenberg/yaah/commit/e57e67ca71a5325a11e4172c01fabfb0b1045cea))
* **git-delta:** skip Unix mode assertions on Windows ([9079f16](https://github.com/buchenberg/yaah/commit/9079f169b9c2c9c2c61f076a36f7ccc213c8b6ba))
* **parity:** bound the closed-bead guard ([7cbc914](https://github.com/buchenberg/yaah/commit/7cbc91414f9a1420348e968452da419685dde73d))
* **parity:** pin landlock and winacl versions too ([ae62f9d](https://github.com/buchenberg/yaah/commit/ae62f9df57efef9734eec2dc210e2b7739cd3b8d))
* **proposal:** cover malformed mode parsing ([9ce7d7e](https://github.com/buchenberg/yaah/commit/9ce7d7efab6a7a8d445452735c7a7328652eecb7))
* **proposal:** cover the seal-failure decision under cancellation ([cc9b73f](https://github.com/buchenberg/yaah/commit/cc9b73fda4085d6ad286c7916c9d07aa784f42eb))
* **proposal:** exercise the seal-failure branch end to end ([b7a341d](https://github.com/buchenberg/yaah/commit/b7a341db9cd892ad4136766a5ff76dd7fc77c42d))
* **proposal:** exercise truncated conflict envelopes ([8811244](https://github.com/buchenberg/yaah/commit/8811244f34ebce53825635fd433832ec65089699))
* **runner:** cover the post-run degraded confinement fact ([c57ba35](https://github.com/buchenberg/yaah/commit/c57ba358ea451279d911527d2cdd2c340fe155ce))
* **tools:** gate parity-record wiring facts on the host like production does (yaah-voz1) ([6517452](https://github.com/buchenberg/yaah/commit/65174523f3d3d19a28b1ec3c18c4f5cab243bd59))
* **workspace:** actually pin the modeFromSandbox gate ([9587152](https://github.com/buchenberg/yaah/commit/958715246ae035e4c42a610105e1d682d0576cf1))
* **workspace:** read the symlink mode instead of assuming Linux's 0777 ([c6c477b](https://github.com/buchenberg/yaah/commit/c6c477bc539806c32fa483a0d1a825fa7a4ff630))
* **workspace:** skip the mode-fidelity assertion where modes do not exist ([03ae195](https://github.com/buchenberg/yaah/commit/03ae1953f0cab10e1fc1641ff3979406b3adb179))
* **worldinfo:** cover the jail-phrase producer, not just the renderer ([df122eb](https://github.com/buchenberg/yaah/commit/df122eb7df98040553a13184906b260b223601c7))

## [0.135.0](https://github.com/buchenberg/yaah/compare/v0.134.0...v0.135.0) (2026-11-04)


### Features

* **tui:** one-row spacer between the prompt echo and the conversation ([fb911cd](https://github.com/buchenberg/yaah/commit/fb911cda3e21ac20d4c20461b6ac88bd31201335))
* **tui:** sticky per-question headers, scroll-derived pin ([1e4c0f1](https://github.com/buchenberg/yaah/commit/1e4c0f1129dd79db8254ac9adf3432c7142a2585))


### Bug Fixes

* **tui:** pin reconciliation deadlocked the app inside the draw ([6e278a7](https://github.com/buchenberg/yaah/commit/6e278a7fa630c4c62aa6799cc48bafe5fda7708e))
* **tui:** response separator collapse + spacer + sticky per-question headers ([06b3358](https://github.com/buchenberg/yaah/commit/06b3358bf38d22c7a603534f6a2bed99648579e6))
* **tui:** stop response chunks from collapsing their blank separator line ([7d02046](https://github.com/buchenberg/yaah/commit/7d02046053bdfb5950ab7b644c7dfb89207c10dd))


### Documentation

* architecture audit 2026-11 (yaah, goatherd-runtime, kernel, croft) ([80dd779](https://github.com/buchenberg/yaah/commit/80dd779fe076e6e5bfdc1806ad89bf3622b91082))
* **plans:** track plan/build-mode clarity and infopane restructure plans ([1e59d5b](https://github.com/buchenberg/yaah/commit/1e59d5b3464f05a0ba21cc3077c6e8a4f8d89a8f))
* track completed plan docs + 2026-11 architecture audit ([72832cf](https://github.com/buchenberg/yaah/commit/72832cfae3858fdb38a734df165bb7fb24512bfc))

## [0.134.0](https://github.com/buchenberg/yaah/compare/v0.133.0...v0.134.0) (2026-11-04)


### Features

* /fix: prefixes. ([32ccaa2](https://github.com/buchenberg/yaah/commit/32ccaa29883b4839595bf530e23f4ad88a9bfda6))
* **acp:** add command palette, structured subagents, and auth logout ([ac39743](https://github.com/buchenberg/yaah/commit/ac39743db996aa006eab93336738442f5be7a758))
* **acp:** add plan/build modes and reject dropped media ([44e246b](https://github.com/buchenberg/yaah/commit/44e246b63ba34c8f5a1f833f5813452f82627537))
* **acp:** add plan/build modes and reject dropped media ([c3bda44](https://github.com/buchenberg/yaah/commit/c3bda44bbd9f6aeb8a05b3313229073b30106340))
* **acp:** bridge client filesystem and terminal capabilities ([cdcee64](https://github.com/buchenberg/yaah/commit/cdcee64655fbed9b8c5cff76a32dfbbe12d19ccf))
* **acp:** bridge client filesystem and terminal capabilities ([dd54214](https://github.com/buchenberg/yaah/commit/dd54214610183ff7aa9b6b91b667fa402733f9bf))
* **acp:** command palette, structured subagents, and auth logout ([efa3d34](https://github.com/buchenberg/yaah/commit/efa3d34b8125f3303d8650a530da309b6530e5d4))
* **acp:** expose mode as a config option and add UI switches ([0f786bf](https://github.com/buchenberg/yaah/commit/0f786bfacc13e5617c933c8ed36d0427aaf767c8))
* **acp:** expose mode as a config option and add UI switches ([1f5304b](https://github.com/buchenberg/yaah/commit/1f5304b163552cceadd28c3a84275dd086c17174))
* **bench:** add a two-task long-horizon suite ([12a2d5d](https://github.com/buchenberg/yaah/commit/12a2d5d707f7bbcd8d3dce01efaa03f01faac1e0))
* **bench:** add a two-task long-horizon suite ([03b7769](https://github.com/buchenberg/yaah/commit/03b7769a595e9c754bed862dcac9994ce16114ec))
* **conflict:** aggregate conflict evidence for prevention ([5aa289f](https://github.com/buchenberg/yaah/commit/5aa289f4f35c855e79c41333425b09d5db72fbda))
* **conflict:** aggregate conflict evidence for prevention ([8a0b527](https://github.com/buchenberg/yaah/commit/8a0b5272e9e0976bc860427cf5334d9eda3fe7fd))
* **container:** durable proposals, per-role doctor, container pruning ([af7bd47](https://github.com/buchenberg/yaah/commit/af7bd47fabb816a9463e6ea7c23be472ec28665a))
* **container:** durable proposals, per-role doctor, container pruning ([2b36061](https://github.com/buchenberg/yaah/commit/2b36061fb48557dceba66d51011d2c6641db8055))
* **container:** retain proposals in container sessions ([67d94de](https://github.com/buchenberg/yaah/commit/67d94de25e919280669a455b83beb5b2c40335ce))
* **container:** retain proposals in container sessions ([42bf395](https://github.com/buchenberg/yaah/commit/42bf3954179218ea2800dc26568aede8ab31e898))
* **container:** seal proposals from the snapshot change set ([6d04730](https://github.com/buchenberg/yaah/commit/6d04730eb57cec080d4acb42ea4a5c749c91dc87))
* **container:** seal proposals from the snapshot change set ([750e505](https://github.com/buchenberg/yaah/commit/750e5058e63311def1561bbbc8158d0df5bf0384))
* **container:** settle container proposals as a GitDelta manifest ([a64a30e](https://github.com/buchenberg/yaah/commit/a64a30ef0bb070b1928e27a255389d96cfc0aa3e))
* **container:** settle proposals as a GitDelta manifest ([58c1410](https://github.com/buchenberg/yaah/commit/58c1410fb8dbe5d8a1336f206f04f47c7007d446))
* **container:** sibling report worlds in container sessions ([2f80b38](https://github.com/buchenberg/yaah/commit/2f80b387d8c7bbe05f4e6b6807b9f4fdf88c0338))
* **container:** sibling report worlds in container sessions ([2341831](https://github.com/buchenberg/yaah/commit/2341831b6f69ca3abfcf343ae1412ca3895f645d))
* **dispatch-world:** report-lane container worlds (yaah-ihfh.3) ([380db3e](https://github.com/buchenberg/yaah/commit/380db3ed5b42dc697a735ec63b0ae3c38161c7c2))
* **dispatch:** lower grants and network onto container worlds ([d45e15b](https://github.com/buchenberg/yaah/commit/d45e15b634b3f751522d27aa75db1b82186a338e))
* **dispatch:** lower grants and network onto container worlds ([1591527](https://github.com/buchenberg/yaah/commit/1591527cf0cdffa887de2a50131ed75ba1caa530))
* **grants:** world-relative read/write grants to multi-root confinement (yaah-ihfh.2) ([203decb](https://github.com/buchenberg/yaah/commit/203decb7549e5ac4a2ec0332b42a17e8750ff5b7))
* **jail:** enable macOS Seatbelt containment ([2b3c02e](https://github.com/buchenberg/yaah/commit/2b3c02eceb953c3425ccfb5217459394869d044a))
* **jail:** enable macOS Seatbelt containment ([99efb4a](https://github.com/buchenberg/yaah/commit/99efb4a67113e584850aa408ab9a2cb57f5ed5cf))
* kernel-first session deletion (retention wiring, yaah-1e6g) ([a4a9489](https://github.com/buchenberg/yaah/commit/a4a94899bc58984fb8a27736a74a367d945a92e3))
* kernel-first session deletion (retention wiring, yaah-1e6g) ([6e7df13](https://github.com/buchenberg/yaah/commit/6e7df1341c4c5649fb0af4288adbafb94acf66df))
* **memory:** keep one-shot recall when the store has something to recall ([c8a453a](https://github.com/buchenberg/yaah/commit/c8a453a26c0cc37e05b8b91bd116c3e389c4fd27))
* **memory:** keep one-shot recall when the store has something to recall ([101d889](https://github.com/buchenberg/yaah/commit/101d8898bfc75b90ef46f2947d8e9bf47ac28214))
* persist session mode across resume ([3aa3f01](https://github.com/buchenberg/yaah/commit/3aa3f0188419c2a5e7cd1327d8ef6ec80f22b60e))
* **proposal:** add conflict views and explicit three-way apply ([8c171df](https://github.com/buchenberg/yaah/commit/8c171dfda340fcfb8ed1aac110a68d30a5b161d5))
* **proposal:** add conflict views and explicit three-way apply ([bdbf2ce](https://github.com/buchenberg/yaah/commit/bdbf2ced7704c43d7e6c2622e156326fca06035f))
* **proposal:** add typed content-aware conflicts ([ac29b32](https://github.com/buchenberg/yaah/commit/ac29b32535a59016ce588c5041ad5e0ceb4448e8))
* **proposal:** add typed content-aware conflicts ([142b03b](https://github.com/buchenberg/yaah/commit/142b03b91800d01a6c6041f44ee9a06b8359f620))
* **proposal:** record review proposal and decision facts ([53407d7](https://github.com/buchenberg/yaah/commit/53407d780dac8d92533abbf153c88a1b4f79dda6))
* **proposal:** record review proposal and decision facts ([e27a157](https://github.com/buchenberg/yaah/commit/e27a1572b80830d5138ee7e575e140349e59fff2))
* **subagent:** dispatch worlds, world-relative grants, and the Shepherd parity ledger ([59373a2](https://github.com/buchenberg/yaah/commit/59373a2ab778d314bc96abaab05ffe9a68fd1758))
* **subagent:** dispatch-world ladder + parity ledger (yaah-ihfh) ([cd4b32c](https://github.com/buchenberg/yaah/commit/cd4b32cb8c4ffbf579dd3d4d5348ad5fe0533b33))
* symmetric mode directive + in-band mode switch notices ([b54d763](https://github.com/buchenberg/yaah/commit/b54d7635003e7a46f467ccaa8881f767633c780f))
* **trace:** record session content facts and rebuild transcripts ([1c035c2](https://github.com/buchenberg/yaah/commit/1c035c25095581e6a182909eb54c7ab96ad0d90a))
* **trace:** record session content facts and rebuild transcripts ([ba239f1](https://github.com/buchenberg/yaah/commit/ba239f11dcf57d12ac49ebcd5e8c5d87da3dd52b))
* **tui:** containment/paddock split with resolution and backend identity ([fe1bd72](https://github.com/buchenberg/yaah/commit/fe1bd7201c6ae1ae0811ad35fbeded5752d11f23))
* **tui:** containment/paddock split with resolution and backend identity ([#754](https://github.com/buchenberg/yaah/issues/754)) ([2661b7c](https://github.com/buchenberg/yaah/commit/2661b7c54ec08bf339cbba6403833ff71ab0f131))
* **tui:** info pane usage split and World dissolve (yaah-aq70) ([#745](https://github.com/buchenberg/yaah/issues/745)) ([5d7932e](https://github.com/buchenberg/yaah/commit/5d7932ea296c34daf9751bd14ac30806d7b4fb4d))
* **ui:** surface workspace and dispatch world in every UI ([5feda39](https://github.com/buchenberg/yaah/commit/5feda397f6e6c8072334f504c7528a28a692fe6f))
* **ui:** surface workspace and dispatch world in every UI ([ca3b3f1](https://github.com/buchenberg/yaah/commit/ca3b3f1cf68a10e68fd204e824943c68595ae8b5))
* widen plan mode to the inspection set (admit plan, git, staticcheck) ([1c9d138](https://github.com/buchenberg/yaah/commit/1c9d138cbe899c96c0a9ca03bdb14c76a0cc84c4))
* **workspace:** record accepted container changes as typed trace effects ([b93975c](https://github.com/buchenberg/yaah/commit/b93975cb2d4675f0e46445726bdbc1cfc3b8a0f1))
* **workspace:** record accepted container changes as typed trace effects ([5515fa4](https://github.com/buchenberg/yaah/commit/5515fa49b4881d95ca5d58b887ac64a43ea0fd3e))
* **workspace:** route the container lane through the goatherd sandbox seam ([3e9a7e9](https://github.com/buchenberg/yaah/commit/3e9a7e9a71ff376d8296b19bde1a0fc545078202))
* **workspace:** route the container lane through the goatherd sandbox seam ([afcbc94](https://github.com/buchenberg/yaah/commit/afcbc94eb2d96e0a09458e942d2d3152c481984d))


### Bug Fixes

* **acp:** address tier-3 review findings ([3bcded0](https://github.com/buchenberg/yaah/commit/3bcded07d56ac0853d0d872dea0267eb4aa689e0))
* **acp:** answer batches per request and harden fallback ids ([bfa4bcc](https://github.com/buchenberg/yaah/commit/bfa4bcc39cd7106d0721e70d2729b011c6145e62))
* **acp:** close remaining client workspace gaps ([ec52e67](https://github.com/buchenberg/yaah/commit/ec52e6798292d56f372e90365a84ea395361095f))
* **acp:** enforce plan mode at execution and harden modes ([69d6bf7](https://github.com/buchenberg/yaah/commit/69d6bf7fa9983e3fa20b46ae2d4d0f9d31e50eee))
* **acp:** harden client workspace bridge ([bae9cc8](https://github.com/buchenberg/yaah/commit/bae9cc863ddd7dcc9cafd5ccbb67fecf2355a409))
* **acp:** keep unwired list/delete method-not-found ([ebb734a](https://github.com/buchenberg/yaah/commit/ebb734abd2fd30da20127ecec5702afc1e0276dd))
* **acp:** use platform shell in late-terminal-create test ([e46953d](https://github.com/buchenberg/yaah/commit/e46953d986049a6f2022b67f13f31e0ed1f8df7a))
* address CI and review feedback ([901a71a](https://github.com/buchenberg/yaah/commit/901a71a498a2540c4cb18138f17385cbbee65045))
* address remaining review findings (persistence, no-op switch, sandbox order, parity) ([958beaf](https://github.com/buchenberg/yaah/commit/958beafd041b067fe982131734143d5399394841))
* **agent:** address review round 2 — skipped-method rendering, nil-resp guard, adaptive neutrality ([ecfcf07](https://github.com/buchenberg/yaah/commit/ecfcf077df471be3f312bdf3a0204a696cd68dfb))
* **agent:** arm stuck-child watchdog at world readiness, distinct startup verdict (yaah-95ri.2, yaah-95ri.3) ([df88db3](https://github.com/buchenberg/yaah/commit/df88db36a2972de3d7e97cd9e7ceb1e0e25db6ff))
* **agent:** close review findings on the stuck-child watchdog (yaah-95ri.2, yaah-95ri.3) ([692035d](https://github.com/buchenberg/yaah/commit/692035dee176eefe54c06b48653ff1742099b8af))
* **agent:** enforce every non-full tool level at dispatch ([bc4c54d](https://github.com/buchenberg/yaah/commit/bc4c54d4d59e02cb6c416eccc93972d3f2a7ff61))
* **agent:** persist swap state on the client; drop the dead signature predicate ([5f49b8d](https://github.com/buchenberg/yaah/commit/5f49b8dfe97ad16a33aaf5b6ad2fa68a82227abb))
* **agent:** preserve tail budget, cap excerpt args, un-divide raw gate ([a61eb14](https://github.com/buchenberg/yaah/commit/a61eb14554b7685f1d09e61fd8619e2a27dee97a))
* **agent:** repair the duplicated heartbeatInterval from the helper insertion ([49f81b3](https://github.com/buchenberg/yaah/commit/49f81b36c44c3116e2feb8e31b22fc1bc2b9e0e2))
* **agent:** review fixes — doc-comment attachment, signature-provenance doc, softened attribution ([2c376c6](https://github.com/buchenberg/yaah/commit/2c376c687a6b9059968b7197d194c5344f7bdd37))
* **agent:** review fixes — no summary install over unchanged history; length reject on chunk/merge paths ([6612d17](https://github.com/buchenberg/yaah/commit/6612d1763aa56cfa4f0b272e4223d045bda2adf7))
* **agent:** swap provenance on the credential-rotation path too; persistence test ([8b615c8](https://github.com/buchenberg/yaah/commit/8b615c84cfbe2996fbf4b86488f571465e80a546))
* **agent:** tune compaction semantic engine per 2026-11 audit ([7bbb604](https://github.com/buchenberg/yaah/commit/7bbb604aa77e06ff5f4db3d70bcad450f131d364))
* **bench:** accept goatherd runtime settlement schemas in verifiers ([af0d6c6](https://github.com/buchenberg/yaah/commit/af0d6c65d9aef15d7d8d2e31d364957a9214078e))
* **bench:** accept goatherd runtime settlement schemas in verifiers ([25d2ee9](https://github.com/buchenberg/yaah/commit/25d2ee966ae574939473a73a9671592272456540))
* **bench:** account OpenCode child tokens and null DB fields ([35a32c0](https://github.com/buchenberg/yaah/commit/35a32c007ff8ffe5176423eca6c16c568aac656a))
* **bench:** count stream child sessions and unknown steps accurately ([40b6347](https://github.com/buchenberg/yaah/commit/40b6347b77e83ecb19415c531c65db9750c76101))
* **bench:** disambiguate recovery sealed-output helper and harden worktree check ([92a1c8f](https://github.com/buchenberg/yaah/commit/92a1c8f8ecb84465ac371b45ecce3c3b388520ab))
* **bench:** harden metrics schema and update pricing ([cf5291b](https://github.com/buchenberg/yaah/commit/cf5291b03fb9e800237473cfbc89b2afbc537c27))
* **bench:** harden the deterministic mock provider ([36d51ef](https://github.com/buchenberg/yaah/commit/36d51ef462f9ecd78f221f1031e78e16e186c203))
* **bench:** keep child stream totals and distinguish unknown steps ([8a312fe](https://github.com/buchenberg/yaah/commit/8a312fe87e7bf6b66d10d56eb1a0fa8745dc9eb3))
* **bench:** keep DB-path unknown steps consistent with stream fallback ([02d1615](https://github.com/buchenberg/yaah/commit/02d1615fb00a5c28a3ed42fae5acc0a88971e135))
* **bench:** make OpenCode session DB authoritative ([6d5b0bb](https://github.com/buchenberg/yaah/commit/6d5b0bb49638ea6bc3ef7b245bc9efbfb9f7bdb2))
* **bench:** replace removed small_model key in bench configs ([#753](https://github.com/buchenberg/yaah/issues/753)) ([aa9c0aa](https://github.com/buchenberg/yaah/commit/aa9c0aa37d9f8038879bf8b61158c6336a1beec2))
* **bench:** separate mock validation from response building ([fe0a658](https://github.com/buchenberg/yaah/commit/fe0a65890124d1caad6ef3a7b45e1c4da9a9f6c9))
* **bench:** tolerate infinite JSON values and case-insensitive columns ([4918b65](https://github.com/buchenberg/yaah/commit/4918b65a13d974a6e145eef606967469e01ede6d))
* close plan-mode mutating escapes (review follow-ups) ([2e4e72f](https://github.com/buchenberg/yaah/commit/2e4e72f14f21960bbb66b5ccad28da750e31bf58))
* **conflict:** address evidence tracker review feedback ([a4ca629](https://github.com/buchenberg/yaah/commit/a4ca6296633a74168877f907b9802cb7f94d34bd))
* **conflict:** harden shell and snapshot evidence ([f0cc716](https://github.com/buchenberg/yaah/commit/f0cc71637e25c126bc226ac657377f71bd10c34e))
* **conflict:** join aggregation by parent session ([c156bf0](https://github.com/buchenberg/yaah/commit/c156bf084044fae55dd58c2e464474853d4fabaf))
* **conflict:** keep unknown snapshots as unverified evidence ([bfccb19](https://github.com/buchenberg/yaah/commit/bfccb1909d47e68c12302153618337ddf6f13637))
* **conflict:** map legacy trace owners to sessions ([2a4fe23](https://github.com/buchenberg/yaah/commit/2a4fe236dfa7ab244a0c7c862f82ff8491472c62))
* **conflict:** record evidence-backed execution conflicts ([b1435f0](https://github.com/buchenberg/yaah/commit/b1435f0d659ac362939dc5b9be60e9ac7436ae30))
* **conflict:** record evidence-backed execution conflicts ([c18e94c](https://github.com/buchenberg/yaah/commit/c18e94c8602d3d5cef6202a9f3451299655a2259))
* **conflict:** report unresolved trace owners honestly ([090d348](https://github.com/buchenberg/yaah/commit/090d348fd635b78252fbec6a99419ac09a42acc0))
* **conflict:** resolve aggregation owners and seal drift ([0f2b42e](https://github.com/buchenberg/yaah/commit/0f2b42e05b035f77bbfc73fe9a196dfd2253d03f))
* **conflict:** resolve relative state paths before URI escaping ([9a4320c](https://github.com/buchenberg/yaah/commit/9a4320cb6ae13f9f8e8d14ac9d6c4fcbb3d86b80))
* **conflict:** scope unresolved counts and escape state paths ([741adf3](https://github.com/buchenberg/yaah/commit/741adf3bc59289a1357d1499f689ffe4cbf3632b))
* **container-settlement:** basis-aware apply + doc accuracy ([9713706](https://github.com/buchenberg/yaah/commit/9713706198634443fce54fcec4e1055583d1f925))
* **container:** address review — pausing is live, role lanes, rehydrate warnings ([775fb31](https://github.com/buchenberg/yaah/commit/775fb3142b084b400b7f9cb2df374de461b34fd7))
* **container:** address snapshot seal review findings ([907d7cd](https://github.com/buchenberg/yaah/commit/907d7cdfd65d16a5884f3495fae1410ca220dbe5))
* **container:** bound the serialized capture release ([e9700de](https://github.com/buchenberg/yaah/commit/e9700deb8bd36d93b16a5cc67d11fbab6b44a145))
* **container:** keep snapshot review when directories change ([774aaa5](https://github.com/buchenberg/yaah/commit/774aaa5b6a4174a486b9c1cda329fc26f623d3db))
* **container:** make container-session sibling worlds reachable ([b91d39d](https://github.com/buchenberg/yaah/commit/b91d39d34f812c19fd19a6a57db82432315b350b))
* **container:** only degrade unavailable worlds; restore dispatch docs ([b587af6](https://github.com/buchenberg/yaah/commit/b587af687c58c4a958ac287cb00ee7de9a1fe0e1))
* **container:** policy fallback, synchronized capture, lane docs ([a4cbabb](https://github.com/buchenberg/yaah/commit/a4cbabba4a49c5ac87c2b156ed49ed631db66511))
* **container:** probe capture releasability before capturing ([ea603b6](https://github.com/buchenberg/yaah/commit/ea603b6851e513c70115c0e59a1737e4b471a060))
* **container:** require a releasable capture for isolated session backends ([848acdf](https://github.com/buchenberg/yaah/commit/848acdf14deef34245da9379856886c27faa7441))
* **container:** serialize capture release and join create failures ([f0b86f0](https://github.com/buchenberg/yaah/commit/f0b86f0eef84c4bc45fa2ef3fa5702c67d2b522e))
* **container:** session select releases capture; avoid chmod; worldinfo ([3b057c6](https://github.com/buchenberg/yaah/commit/3b057c6dd435ed1319e8bcebeb633ce3ed3b09f6))
* **control,acp:** chain the run context through every wait, deny on cancel ([c9023a9](https://github.com/buchenberg/yaah/commit/c9023a91c882a04703083fd7bdc588fff41c3393))
* **control:** bind prompt teardown at send, honor a raced answer ([b8f1539](https://github.com/buchenberg/yaah/commit/b8f1539560d4399d2f6ee9777ad4091cb36872b5))
* **control:** chain the run context into the approval and question waits ([46837a1](https://github.com/buchenberg/yaah/commit/46837a1d508463425a7f774ce7ad89e636280820))
* **control:** chain the run context into the approval and question waits ([4666f32](https://github.com/buchenberg/yaah/commit/4666f324c9a805e14395d84d7331c6d128bf9efe))
* **control:** give the TUI surface its own short delivery bound ([967a548](https://github.com/buchenberg/yaah/commit/967a5481eaac1ef6b6c63ad530a7b26910a0c459))
* discover nested worktree roots in one ripgrep pass ([6eb3f5b](https://github.com/buchenberg/yaah/commit/6eb3f5b4e8d36db8ef655b57c73c7bb8ca8299ca))
* dispatch friction P1s — watchdog arming, startup verdict, availability single-source (yaah-voz1, yaah-95ri.2, yaah-95ri.3) ([2c700ab](https://github.com/buchenberg/yaah/commit/2c700aba64a650a51887c0a36ea22910ebc7154f))
* **dispatch-world:** gate proposal containers and refuse restrictive egress ([72f595d](https://github.com/buchenberg/yaah/commit/72f595d8a2162c668ba0f87ff9700921dc227b6c))
* **dispatch-world:** platform-honest egress test; tidy git_delta comments ([832641a](https://github.com/buchenberg/yaah/commit/832641a9d1a11b1fef06a3dd1d873d3a18a67ab0))
* **dispatch-world:** review fixes — grants honesty, hint path, doctor ([51875a0](https://github.com/buchenberg/yaah/commit/51875a07d92621df8740cb93c7482accb6df739f))
* **dispatch:** close container authority review gaps ([291822e](https://github.com/buchenberg/yaah/commit/291822e97a5d4f7f652ba405e9c558e204bb644d))
* **dispatch:** enforce the documented authority invariants ([a9b4abe](https://github.com/buchenberg/yaah/commit/a9b4abe0d80fc73ff533dbcca96a91b7ee1c8591))
* **dispatch:** reap stale dispatch scopes, cap active dispatches (yaah-95ri.4) ([6176686](https://github.com/buchenberg/yaah/commit/6176686cfcbd9315b52c03a870a084762b6598ae))
* **dispatch:** reap stale dispatch scopes, cap active dispatches (yaah-95ri.4) ([d0cff89](https://github.com/buchenberg/yaah/commit/d0cff89086bb14a4d72027536592a7df13c01004))
* **dispatch:** review fixes — in-flight entries keyed in kernel scope-ID form, worktree-lane mark balanced on every return path ([6c6fcb2](https://github.com/buchenberg/yaah/commit/6c6fcb2c097f4f32afff1a6c46fd4831894b83f8))
* **dispatch:** review fixes for the scope-leak work (yaah-95ri.6) ([e56edea](https://github.com/buchenberg/yaah/commit/e56edeae5edb1a798fcd88a215d0874677d850c8))
* **dispatch:** review fixes for the scope-leak work (yaah-95ri.6) ([3d01e1b](https://github.com/buchenberg/yaah/commit/3d01e1ba399099e189ad4befb22c3ed1588146e4))
* distinguish submodules, handle POSIX root, fail open to native ([bfb41db](https://github.com/buchenberg/yaah/commit/bfb41db9760fb00ece73d42a7bdb767c6a603737))
* **doctor:** load the role registry before per-role world checks ([f0538c6](https://github.com/buchenberg/yaah/commit/f0538c609cf6244989d07be1df3cfdbc9e396659))
* **doctor:** resolve proposal overrides in container sessions; guard session release ([56b8b05](https://github.com/buchenberg/yaah/commit/56b8b05ab6fc5df8e1705be38894f9aed2e4aa0f))
* drop the unused legacy through-cap constant (staticcheck U1000) ([dd0bfc1](https://github.com/buchenberg/yaah/commit/dd0bfc1afc383ac753a91c016e41bb16e7a60e6a))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([5f89845](https://github.com/buchenberg/yaah/commit/5f89845429134c9d0b11fab7b91317da116634ee))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([85a3ef9](https://github.com/buchenberg/yaah/commit/85a3ef97fb358a787d75a0c370ebd083b138f115))
* **errorclassify:** accurate advice for thinking-replay on swapped-in providers (yaah-31j) ([49f5482](https://github.com/buchenberg/yaah/commit/49f5482b9a5dbce5aa77141fcf5aa0471016bfe0))
* **errorclassify:** accurate advice for thinking-replay on swapped-in providers (yaah-31j) ([10b7cc8](https://github.com/buchenberg/yaah/commit/10b7cc894907d4b81a68cb2753d59cc1de27db6d))
* **errorclassify:** discriminate the replay cases by swap state, not signatures ([41f7dfa](https://github.com/buchenberg/yaah/commit/41f7dfa76ce02a408f8604458d282b1ed3b33f7b))
* **errorclassify:** drop yields to overflow remedies on status 0 too ([1fc81c4](https://github.com/buchenberg/yaah/commit/1fc81c45c2549f1389f70116d66bbffe4091bd06))
* **errorclassify:** scope the overflow yield to 400 only ([c7a7422](https://github.com/buchenberg/yaah/commit/c7a74228d25ee35e66997f0bf051e62590795362))
* **errorclassify:** strip response_format on 422 extra_forbidden rejections (yaah-n7k) ([6529b89](https://github.com/buchenberg/yaah/commit/6529b8994375b34eb64c806a03bc09e52ab68477))
* **errorclassify:** strip response_format on 422 extra_forbidden rejections (yaah-n7k) ([2271b01](https://github.com/buchenberg/yaah/commit/2271b016d87f7e078d41efb12f7ebd2212799ca5))
* **errorclassify:** tighten response_format patterns per review ([1299c2e](https://github.com/buchenberg/yaah/commit/1299c2ecc3f6634522997e9c19344bf0ece379dc))
* fail open for relocated git dirs ([155b3ff](https://github.com/buchenberg/yaah/commit/155b3ff732483ab0ac785530e9a757980fa581c9))
* filter nested-worktree ripgrep results ([2577e7c](https://github.com/buchenberg/yaah/commit/2577e7c6f7d3f51d0dc5e07a61f1b7624f85f7c0))
* **git-delta:** review fixes — backend precondition, Paths contract ([14620dc](https://github.com/buchenberg/yaah/commit/14620dc0e89cf3a2dff7bf52859b374a451e1afd))
* **git-delta:** Windows — fsync needs a writable handle; modes are a no-op ([618a3b2](https://github.com/buchenberg/yaah/commit/618a3b276d8c157fe66c178a83e497a64d6f533b))
* **grants:** review fixes — all-readonly means nothing writable ([dae97bb](https://github.com/buchenberg/yaah/commit/dae97bbd86d78ab0e34dfd1194d92948ceb7a74a))
* handle relocated git dir and .git-suffixed worktree ids ([0ba51ba](https://github.com/buchenberg/yaah/commit/0ba51ba005b415ef9cc2ece9fc0cc6c39c5f5433))
* informative pruning, search skips, actionable write refusals ([e8b4815](https://github.com/buchenberg/yaah/commit/e8b48151b5da3c7ed106790dce6461a3d08e6141))
* informative pruning, search skips, actionable write refusals ([e311ff5](https://github.com/buchenberg/yaah/commit/e311ff5c0f6c6737163e59ce0cac81bf0aac3232))
* locate gitdir admin dir under the .git component ([a8256a6](https://github.com/buchenberg/yaah/commit/a8256a6f58356b3ee169af34f79f3a262e54d50f))
* **memory:** count messages, not session rows, and stop asserting a reason ([26f8a72](https://github.com/buchenberg/yaah/commit/26f8a72de24322b88219d965bfdb999f62aa674f))
* **models:** end the warm loop on a settled retry, and run it for the web too ([6840f71](https://github.com/buchenberg/yaah/commit/6840f718f820ef87be7bac20d5cb7b1643bdd3bf))
* parse gitdir component instead of substring match ([3ff6e49](https://github.com/buchenberg/yaah/commit/3ff6e499ba9df2bb9110c23172fdb6f5a8694917))
* **pipeline:** catch paraphrased intent loops before the acting turn ([#749](https://github.com/buchenberg/yaah/issues/749)) ([3c56e28](https://github.com/buchenberg/yaah/commit/3c56e288a5a8e45c49cc1469888e3fb02d2ef3f9))
* **plan:** close the argument-position escapes left by [#732](https://github.com/buchenberg/yaah/issues/732) ([b485984](https://github.com/buchenberg/yaah/commit/b485984afef7a42a64572ac270030278a72b0947))
* **plan:** close the argument-position escapes left by [#732](https://github.com/buchenberg/yaah/issues/732) ([7b23784](https://github.com/buchenberg/yaah/commit/7b2378432fa4f816d06852ff84abcb5c86baba7b))
* **plan:** stop --sort/--format/--ignore-case passing as listings ([e7b5478](https://github.com/buchenberg/yaah/commit/e7b547844b6b4932e6d1a6c16807c2e9de731547))
* **prompts:** stop hard-naming go_outline in the batching rule ([0abaf09](https://github.com/buchenberg/yaah/commit/0abaf09018f263f51c8b9530fc507635a5c5607e))
* **proposal:** address conflict review feedback ([efc4e79](https://github.com/buchenberg/yaah/commit/efc4e793c701995a80a68bf9cfe54fb4ea864b4a))
* **proposal:** align conflict resolution edge handling ([e3efa45](https://github.com/buchenberg/yaah/commit/e3efa45305396a2b2e6ba84c5f005d92530fd715))
* **proposal:** bound and preserve conflict inspection ([3973c47](https://github.com/buchenberg/yaah/commit/3973c4757997f0a402156b0e9ae038bbc134478b))
* **proposal:** drain the seal-failure decision and bound its reason ([7f321cb](https://github.com/buchenberg/yaah/commit/7f321cb4903f0ebb9b82540bd0d2864fe21e0ddf))
* **proposal:** harden conflict envelope handling ([e4bad6f](https://github.com/buchenberg/yaah/commit/e4bad6f5752ce314390d3c69ceee2bd14e461615))
* **proposal:** harden conflict resolution review findings ([2c0931b](https://github.com/buchenberg/yaah/commit/2c0931b946fc29ddaf0d1144e67995b9cc9778b7))
* **proposal:** join the review pair on seal failure and preserve caveats ([797cde3](https://github.com/buchenberg/yaah/commit/797cde3f03040407f0f3db62dedfa1181e68635f))
* **proposal:** surface path overlaps and parent drift ([8a90466](https://github.com/buchenberg/yaah/commit/8a90466fb4c46c86e98ed1da5212b502058a46ae))
* **proposal:** surface path overlaps and parent drift ([88fdd07](https://github.com/buchenberg/yaah/commit/88fdd076c24a767bdd86cf88809bd12b1cc5dbc9))
* **proposal:** tighten conflict resolution edges ([aba4628](https://github.com/buchenberg/yaah/commit/aba4628cfa9e6222b08ca0b859a10d48c7bddb76))
* **providers:** accept signature-only 400s as replay rejections ([1d07fd3](https://github.com/buchenberg/yaah/commit/1d07fd39731cf7e26958f9ec4dfe2f4c40ed72f6))
* **providers:** fall back when an endpoint rejects unsigned thinking ([f350e2d](https://github.com/buchenberg/yaah/commit/f350e2dc06fc509903e877b4adc8e862c7a2d8c3))
* **providers:** only downgrade replay when the retry proves the rejection ([483fb13](https://github.com/buchenberg/yaah/commit/483fb13b94448376b611a7a5460188c607daac01))
* **providers:** replay unsigned thinking as a thinking block, not text ([c82c3d2](https://github.com/buchenberg/yaah/commit/c82c3d20c5adf2638ff898d3451742eccb6c3ac5))
* **providers:** replay unsigned thinking as a thinking block, not text ([301997f](https://github.com/buchenberg/yaah/commit/301997f5f205ae9f81eb1652e21f6a4c6d9dadbd))
* **providers:** require invalid_request_error for signature-only fallbacks ([adfb819](https://github.com/buchenberg/yaah/commit/adfb8197514917c6b00908486977e1ead455e80e))
* **providers:** stop sending cache_control to providers that reject it ([5a44d54](https://github.com/buchenberg/yaah/commit/5a44d54349bd526742293d0dbc91322f423af583))
* **providers:** stop sending cache_control to providers that reject it ([5b96626](https://github.com/buchenberg/yaah/commit/5b96626f6d98b63eecbb47ca79ed60b410c0054f))
* **providers:** strip reasoning_content on 422 extra_forbidden ([#747](https://github.com/buchenberg/yaah/issues/747)) ([3927cc5](https://github.com/buchenberg/yaah/commit/3927cc516ca98dbc901f133f9ab022302b640814))
* **providers:** tighten the replay-rejection match to replayed thinking ([d4fc745](https://github.com/buchenberg/yaah/commit/d4fc745da1c09c167de0d95026d41f6f429b484a))
* **providers:** treat code-less signature 400s as replay rejections ([7f0841f](https://github.com/buchenberg/yaah/commit/7f0841fe7389a9dc4c336bbcb198cb2304313b99))
* reject submodule gitdirs whose path contains worktrees ([f9323ef](https://github.com/buchenberg/yaah/commit/f9323ef0e91821e4174beb4b6ba30a675d65b0b8))
* **resume:** restore persisted token usage across sessions ([#750](https://github.com/buchenberg/yaah/issues/750)) ([dc7f872](https://github.com/buchenberg/yaah/commit/dc7f8724b50351cf907e4ee6cf9e74691360e4b5))
* review round 2 on retention wiring (yaah-1e6g) ([39ded62](https://github.com/buchenberg/yaah/commit/39ded622ff66a8bbc2f7a4751d0b08a7b9e78437))
* round-3 review findings (sweep guard, unknown-id normalization) ([02c0b13](https://github.com/buchenberg/yaah/commit/02c0b138ed02e267295f09483f6f9fcb910c7a70))
* **runner:** give each dispatch a unique sub-agent scope key ([9d1f870](https://github.com/buchenberg/yaah/commit/9d1f870fb9f1201efd870123ed49cacdf1ccc12f))
* **runner:** give each dispatch a unique sub-agent scope key ([e5ff754](https://github.com/buchenberg/yaah/commit/e5ff754f10af7dc0454bd6b76c097009c4817fc0))
* **runner:** key dispatch scopes by crypto/rand, not the clock ([6437ad7](https://github.com/buchenberg/yaah/commit/6437ad7028be0256f7ecfb06e36e856939be5c18))
* **sandboxfake:** drop the stale relPath doc paragraph ([87c96c0](https://github.com/buchenberg/yaah/commit/87c96c01b06da45df4465954c911fb11cb8daa24))
* **sandboxfake:** enforce the workspace root boundary in relPath ([b57508b](https://github.com/buchenberg/yaah/commit/b57508b8dcb05f08a1a30c35fc4ba416185bd770))
* **sandboxfake:** enforce the workspace root boundary in relPath ([2b4a472](https://github.com/buchenberg/yaah/commit/2b4a4726c958e687a5fa6bd3c8e26fd9442ed2c8))
* **sandbox:** omit host-network tools in container dispatches ([1372ae9](https://github.com/buchenberg/yaah/commit/1372ae9165a4226cfb68f8b02aab20dd02ffe4f2))
* **sandbox:** omit host-network tools in container dispatches ([87d4acd](https://github.com/buchenberg/yaah/commit/87d4acde50efe5d75a17c70c94ad1fa356f18f21))
* **serve:** gate headless prompts and refuse mid-turn compaction ([c5e154a](https://github.com/buchenberg/yaah/commit/c5e154a7bc6f28740829b71443426b8e0f0d39b3))
* **tools:** address retrieval review — floor backstop, honest labels ([e58a9ae](https://github.com/buchenberg/yaah/commit/e58a9aeaae83cf7b7ee73fd493c98a23f78fdd3f))
* **tools:** address review findings on the containment downgrade ([8f93a9c](https://github.com/buchenberg/yaah/commit/8f93a9c01cb7379e58f3deb42b3381eb9f6aff36))
* **tools:** derive the memory-prompt gate from the registry, not intent ([258d5ad](https://github.com/buchenberg/yaah/commit/258d5ad03f28b92896b1726cebb3337de004917e))
* **tools:** drop the append loop staticcheck flagged in the memory gate ([8098589](https://github.com/buchenberg/yaah/commit/809858974203d45bfcf401cc6fdaf799808899da))
* **tools:** let containment:auto degrade when the jail probe fails (yaah-1tkp.2) ([41924ff](https://github.com/buchenberg/yaah/commit/41924ff4746513b9c153fd19acdf7cb48a9a2a6a))
* **tools:** let containment:auto degrade when the jail probe fails (yaah-1tkp.2) ([f66c0d5](https://github.com/buchenberg/yaah/commit/f66c0d5c9b646780a26e1f7a50cb9a56e000be08))
* **tools:** memory/skill retrieval honesty — label the path, surface degradation ([4b63abd](https://github.com/buchenberg/yaah/commit/4b63abdd7c1e6bf821fe8e0e208fdaf2e3bc1c64))
* **tools:** second review round — union literal matches, share labels ([8d592d0](https://github.com/buchenberg/yaah/commit/8d592d06211042c984cafe1814b89979ad48b3be))
* **tools:** stop re-attempting confinement once a downgrade is recorded ([de2d9f8](https://github.com/buchenberg/yaah/commit/de2d9f80de06e83c7afecdcd90125869f335294e))
* **tools:** stop treating --abbrev as a value flag for branch ([ce83abe](https://github.com/buchenberg/yaah/commit/ce83abe37ee1858f48781fd94f8aea0e6dd47dea))
* **tools:** third review round — separate keyword scale, share path labels ([e300873](https://github.com/buchenberg/yaah/commit/e3008733595ca0aa382bb28bc2c12771d841efcf))
* **trace:** drop unused tool-name helper (staticcheck U1000) ([9b5b282](https://github.com/buchenberg/yaah/commit/9b5b282fc16683e57460e9ff31bf6eee668df913))
* **trace:** match advertised cwd and runtime containment class ([d90217d](https://github.com/buchenberg/yaah/commit/d90217debfc9f1464f70bc10a0e809471968e4bc))
* **trace:** wire orchestrator store and address review findings ([f705320](https://github.com/buchenberg/yaah/commit/f705320a1b40daa6cb9912497db8015141d83a6b))
* **tui:** mirror the prompt_caching knob in the pane; correct the sub-agent doc list ([35b1731](https://github.com/buchenberg/yaah/commit/35b173160becd233b5aac014d56a46f738055a4c))
* **tui:** serialize compaction with runs and reconcile the persist cursor ([d00a701](https://github.com/buchenberg/yaah/commit/d00a701e03fda0f34eaed728a3c865289ec3c9de))
* **tui:** serialize prompt runs so a mid-turn Enter cannot fork session history ([3d17696](https://github.com/buchenberg/yaah/commit/3d176960b195ed1feeb31991a4ffb83d2aaf3920))
* **tui:** serialize prompt runs to stop concurrent-run history loss ([df9743d](https://github.com/buchenberg/yaah/commit/df9743d097a2d551e56701b120c77283f8066eaa))
* **tui:** show the resolved middleware pipeline in the info pane ([f466a3f](https://github.com/buchenberg/yaah/commit/f466a3f4f3c4c3c53667e42c762bb6ad96e22983))
* **tui:** show the resolved middleware pipeline in the info pane ([e62bddd](https://github.com/buchenberg/yaah/commit/e62bddd30f9418257edbe548f6d936f952d55481))
* **ui:** address PR review — background world seeding, report-lane fidelity ([82fea96](https://github.com/buchenberg/yaah/commit/82fea969ad1a942d5a2e0d0b314e061097f9f883))
* **ui:** render session mode and correct config-option docs ([4304f7d](https://github.com/buchenberg/yaah/commit/4304f7d74c998e479b9a56310dc5497ac08eff7e))
* **update:** age-gate swap-script cleanup and report pending state only when acting ([ad95d12](https://github.com/buchenberg/yaah/commit/ad95d12bc4950792c3db08a5619ad36cecd55bba))
* **update:** derive the script lifetime constants and keep the offline pending signal ([c673621](https://github.com/buchenberg/yaah/commit/c67362184c5e455af1f84be0b48fd4b8d36dc5da))
* **update:** retry the Windows swap and report the real outcome ([1c84fd3](https://github.com/buchenberg/yaah/commit/1c84fd3a39fb12bc09c4e20cdc4ae2af64e95878))
* **update:** retry the Windows swap and report the real outcome ([3120aa7](https://github.com/buchenberg/yaah/commit/3120aa7ad7a87aa8ccee8c931661795c2707f653))
* **update:** share install-dir resolution, serialize swap scripts, cover the script in CI ([34a97e3](https://github.com/buchenberg/yaah/commit/34a97e359c2fb5dd7f6650a5b689521a602ea2bc))
* **web:** keep the dispatch world on the start frame only ([42873d2](https://github.com/buchenberg/yaah/commit/42873d2b739bb03c0f1b6af25a6e9f7887eb145a))
* **workspace:** make the config-passthrough test platform-independent ([79904da](https://github.com/buchenberg/yaah/commit/79904dabc1681d11ea680f52f8516e637ecf873c))
* **workspace:** mode changes made in a container session survive accept ([e998e9b](https://github.com/buchenberg/yaah/commit/e998e9b39e56ce6a18a9d9e2b193f97f00d97515))
* **workspace:** never impose a guessed mode on the host during apply-out ([9782c0d](https://github.com/buchenberg/yaah/commit/9782c0d46d97c7e31b2ecc52a64009f162460f7c))
* **workspace:** respect .gitignore in the container copy-in (yaah-f19x) ([ea73521](https://github.com/buchenberg/yaah/commit/ea735214f9905c4de1cd2af5745d4c8d3472c225))
* **workspace:** respect .gitignore in the container copy-in (yaah-f19x) ([343c7e5](https://github.com/buchenberg/yaah/commit/343c7e5905d92f10afe9622913048f715f776355))
* **workspace:** review fixes — consume the approval, lock the sink, sharpen two tests ([670a418](https://github.com/buchenberg/yaah/commit/670a4185db8b873ddf02ba04092d7776a4a267ae))
* **workspace:** review fixes — say "unknown" not "0", and make the sink lock real ([6b6725a](https://github.com/buchenberg/yaah/commit/6b6725a3e5ec2278de0dc9c906f98646c92073b4))
* **worldinfo:** single jail probe per Derive, paddock wording for nil backend ([82ab0b6](https://github.com/buchenberg/yaah/commit/82ab0b671fa26a60a5041e01beff4a5e0aa6d928))
* **worldinfo:** single-source the dispatch-world availability policy (yaah-voz1) ([6374dd6](https://github.com/buchenberg/yaah/commit/6374dd60144347bb1233854090654f9f372eee33))


### Performance Improvements

* **tools:** gate unusable tools out of the main-session registry ([3024033](https://github.com/buchenberg/yaah/commit/30240331ab09207ef8a1d6b13cfc3e9e935dc908))
* **tools:** gate unusable tools out of the main-session registry ([b0bc407](https://github.com/buchenberg/yaah/commit/b0bc407d9951a0f91f42b2953dc88500778f80d9))


### Code Refactoring

* **acp:** drop the legacy modes field ([c5e0554](https://github.com/buchenberg/yaah/commit/c5e0554b3ccef903d2b57982d2a44a4443d921dd))
* **control:** one shared control-plane bridge for question/approval/model-catalog ([ce6675d](https://github.com/buchenberg/yaah/commit/ce6675d8eb382aa82bc51975e9dcfdeee50026f1))
* **control:** one shared control-plane bridge for question/approval/model-catalog ([cb1d28a](https://github.com/buchenberg/yaah/commit/cb1d28ae9a2c691504c1f4622b3cec7a6c4ea404))
* decompose newAgentSessionWithOptions into staged constructors ([68ff4bb](https://github.com/buchenberg/yaah/commit/68ff4bb9044e5f0642ecffb26f14aaf8a7976b12))


### Documentation

* **acp:** keep moved function comments with their functions ([1950d74](https://github.com/buchenberg/yaah/commit/1950d7488436d064751b494fab70d71958f2b29b))
* **acp:** remove stale modes references ([34c3a3b](https://github.com/buchenberg/yaah/commit/34c3a3ba903257311a5d74dcb4b1d40eb81b06eb))
* **bench:** fix cross-references and a two-run citation ([6d36d30](https://github.com/buchenberg/yaah/commit/6d36d3094f03a732455db50ef3e99552b5707515))
* **bench:** name the commit the gated runs actually reproduce from ([8e7b4a4](https://github.com/buchenberg/yaah/commit/8e7b4a42fce2f356612be4c446278c4c01780385))
* **bench:** one results table, with the narrative moved to HISTORY ([fad7271](https://github.com/buchenberg/yaah/commit/fad7271906d2671f287f900b8f8d740fa195969a))
* **bench:** record 2026-11-04 three-way rows (yaah a61eb145 / hermes / opencode) ([30230b5](https://github.com/buchenberg/yaah/commit/30230b5a9ab7d02437a7f4c4dbba9e172100cd2c))
* clarify the three-way output note ([acd539e](https://github.com/buchenberg/yaah/commit/acd539e6bd8a5c88987b311f63e8ca058cf4203c))
* **conflict:** decline preventive path claims for now ([73f53c3](https://github.com/buchenberg/yaah/commit/73f53c32829f53004236b16d9ccc41028c91bda1))
* **conflict:** decline preventive path claims for now ([c692809](https://github.com/buchenberg/yaah/commit/c692809f7deeb8978904b704bce34e7316aca038))
* **conflict:** schedule conflict aggregation before prevention ([e2d0fd1](https://github.com/buchenberg/yaah/commit/e2d0fd1e10fbd7882288f4128b8876123277c0be))
* describe container-lane tool omission and pin sandbox mode ([673187d](https://github.com/buchenberg/yaah/commit/673187d9da04b8dde2497b80ae4d7e8c90c7be41))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([72c2486](https://github.com/buchenberg/yaah/commit/72c2486aed7d6fad084ea3cef6bbce5ec5ca1dec))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([2120b08](https://github.com/buchenberg/yaah/commit/2120b0806e8140836fc2a63bccb7a6b5c1397115))
* keep three-way output columns comparable ([06f73d5](https://github.com/buchenberg/yaah/commit/06f73d570113848a3fe4c715c4309bd81772cca9))
* **parity:** GitDelta design and D11 for container settlement ([a881f04](https://github.com/buchenberg/yaah/commit/a881f042acda32f194c52a42d443a9e233911ac5))
* **parity:** pins for croft-dlb; the blocker is settlement wiring ([97282e5](https://github.com/buchenberg/yaah/commit/97282e55008a7aefbf74ce1a8fe1e619d910ae28))
* **parity:** publish the full Shepherd scorecard and owner map ([440b8e1](https://github.com/buchenberg/yaah/commit/440b8e1805acc83789814ee7f1eb0006df2a3964))
* **parity:** publish the full Shepherd scorecard and owner map ([944b155](https://github.com/buchenberg/yaah/commit/944b155ac0ee1f472b4272d12f01aca7ec96023a))
* **parity:** tighten the scorecard guard and record the mode decision ([a8a1abd](https://github.com/buchenberg/yaah/commit/a8a1abdeed792ec41c7f2485b35e73b572b115c5))
* **prompts:** align container-lane and supervisor guidance ([871b229](https://github.com/buchenberg/yaah/commit/871b229ba8f6d61c3be11ccefae5c368869cb8cf))
* **prompts:** align container-lane and supervisor guidance ([75891ec](https://github.com/buchenberg/yaah/commit/75891ec0ec1bdf104393e9e57d31633f89a3e774))
* **prompts:** condition apply_out guidance on tool availability ([1e04180](https://github.com/buchenberg/yaah/commit/1e04180ebe08d19c055d1099910871dbf40c8976))
* **prompts:** tighten envelope provenance and lane wording ([2050688](https://github.com/buchenberg/yaah/commit/2050688275c4f0b8221469a530e7fcce1632b4fb))
* **proposal:** align duplicate comments with emitted view ([2a7297c](https://github.com/buchenberg/yaah/commit/2a7297cf4311ccfa5a3713ff9577274dfd99abbb))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([9ab910f](https://github.com/buchenberg/yaah/commit/9ab910f6715ec0ed800f6475b3d1e23ca67fae13))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([95a4fcb](https://github.com/buchenberg/yaah/commit/95a4fcb35b63a02e8b7a5ecfae9675487fdf3275))
* reconcile documentation drift and add inventory gates ([c3153ab](https://github.com/buchenberg/yaah/commit/c3153ab92d0fb39a245a2caf7710058a62a85ec8))
* reconcile documentation drift and add inventory gates ([a7f8d11](https://github.com/buchenberg/yaah/commit/a7f8d1192f30230588d79df3573e8eea5f7f418c))
* record evidence-guard live recapture and threshold evidence ([8eb063f](https://github.com/buchenberg/yaah/commit/8eb063ff5d805dd18a5fdea3836becceb6569941))
* record evidence-guard live recapture and threshold evidence ([0fca251](https://github.com/buchenberg/yaah/commit/0fca2517e3b66e1af30e25b186e4b31810af2e4a))
* **storage:** include refusal and clarify argument caps ([eb6e74a](https://github.com/buchenberg/yaah/commit/eb6e74af53e3069318771937a140b12a1b241809))
* **storage:** record the state.db/trace.db two-tier contract ([1229278](https://github.com/buchenberg/yaah/commit/1229278d87f6459b9f8aa9e76392394aceac99c5))
* **storage:** record the state.db/trace.db two-tier contract ([82bf9a3](https://github.com/buchenberg/yaah/commit/82bf9a3889416bd938386c80fda7654a0a992048))
* sweep stale gitsandbox references after the wrapper retirement ([ead34c2](https://github.com/buchenberg/yaah/commit/ead34c233a8040cb64240442ec68e31b7521bf49))
* sweep stale gitsandbox references after the wrapper retirement (yaah-bp4 closed) ([631b8e0](https://github.com/buchenberg/yaah/commit/631b8e0b229251ffd8aa03d81d2b6f94a00dfe2f))
* **test:** review fixes — WithWritableRoots semantics, assert refusal ([c438050](https://github.com/buchenberg/yaah/commit/c4380505f37d83204fd646f40f476d6e3186b42c))
* **tools:** correct the downgrade short-circuit rationale and test placement ([4d5e686](https://github.com/buchenberg/yaah/commit/4d5e6868e3de05042882de0a001eda50a61b148c))
* **trace:** put helper comments on the right functions ([3a14ee7](https://github.com/buchenberg/yaah/commit/3a14ee7c86451de1d2a8559989523095f91afc43))


### Tests

* **acp:** add direct unit coverage and split the server ([7a69a0f](https://github.com/buchenberg/yaah/commit/7a69a0fb406002eae99f17aa84e00e39e66fb123))
* **acp:** add direct unit coverage and split the server ([2b41d57](https://github.com/buchenberg/yaah/commit/2b41d57e9e4ee41538ab82627f02b9411c17f995))
* **acp:** canonicalize temporary workspace paths ([bf56864](https://github.com/buchenberg/yaah/commit/bf568641c33f472dd0a147a662801ae35555e048))
* **acp:** cover batch dispatch and document availability errors ([8336011](https://github.com/buchenberg/yaah/commit/83360119206fa597a584d8d1cec72f4587f20f7a))
* **acp:** cover the elicitation context preference ([89174eb](https://github.com/buchenberg/yaah/commit/89174ebaf36485e4e31753a28dfe0978f6bc1803))
* **acp:** pin the nil-caller-context fallback with a turn cancel ([218f208](https://github.com/buchenberg/yaah/commit/218f2080b89dfd1b2b07deae0d694ee57a3b248d))
* **acp:** remove obsolete single-message batch assertion ([edddabc](https://github.com/buchenberg/yaah/commit/edddabcbd1b323212499a2a063d1d6b5a0a6b82a))
* **agent:** cover the credential-rotation swap path for persisted attribution ([17f411c](https://github.com/buchenberg/yaah/commit/17f411c319f24f8913e52b798f8e9521b962c6c8))
* **agent:** make the rotation fixture's 401 typed ([c4a6fd3](https://github.com/buchenberg/yaah/commit/c4a6fd3cedd5750640ce4b488cab4b8b2a36e276))
* **agent:** separate sub-agent tool-level gate coverage ([ab4110d](https://github.com/buchenberg/yaah/commit/ab4110dc9a3605d00c9abb8677c716bd8c3a614e))
* **conflict:** cover relative state paths ([fb407d2](https://github.com/buchenberg/yaah/commit/fb407d20d608f05f9aba8c61709cc99f53e594f8))
* **container:** assert dispatch teardown in the live lane ([e5e01a8](https://github.com/buchenberg/yaah/commit/e5e01a8eff740d24ef9bab2cf69aec24afbe8a6e))
* **container:** drop the unreachable warning assertion ([f437e8f](https://github.com/buchenberg/yaah/commit/f437e8f46dbd9df1f5707d7011f6791b6595ce17))
* **container:** live dispatch-container proposal lane ([f950681](https://github.com/buchenberg/yaah/commit/f950681089f71befec8914c8b4fc21a0101785ea))
* **container:** live dispatch-container proposal lane ([ad1c2f7](https://github.com/buchenberg/yaah/commit/ad1c2f78a8034ddfc99c3f37ac7d6b83a9b7f378))
* **dispatch:** fail the live shaped case on teardown caveats ([e396bc4](https://github.com/buchenberg/yaah/commit/e396bc4e82243738b06682024267f1f86c0e993a))
* **docs:** avoid deprecated parser.ParseDir ([d4ae67c](https://github.com/buchenberg/yaah/commit/d4ae67c10f2396a4b4e5bebfdd237502aa81eccc))
* **docs:** gate result-envelope field disclosure ([9d2df35](https://github.com/buchenberg/yaah/commit/9d2df35bb76cb7fcc8ee08095002372d6e0ec4fd))
* **docs:** gate result-envelope field disclosure ([8c78cb2](https://github.com/buchenberg/yaah/commit/8c78cb22d40cc30d4b5ba08f3faa5a0c1b95a22d))
* **docs:** harden inventory gates against formatting and local dirs ([68ad1f0](https://github.com/buchenberg/yaah/commit/68ad1f02b5b642602652da38152aa3b2220a310f))
* **docs:** honor build constraints in envelope discovery ([5296cc8](https://github.com/buchenberg/yaah/commit/5296cc8d490aa681f07a0410935bb6fbdfd93208))
* **docs:** keep result-envelope registry explicit ([a089c07](https://github.com/buchenberg/yaah/commit/a089c07f1d418511539c2bee99fde78b3770bd34))
* **docs:** keep the deferral walk root traversable ([e9feb38](https://github.com/buchenberg/yaah/commit/e9feb3865139e57fb31574b1845c81ba82d2a910))
* **docs:** name result envelopes by convention ([ee92a19](https://github.com/buchenberg/yaah/commit/ee92a19466078e7b7b66c4026b01559bc794f777))
* **docs:** require code-formatted fields and cover new envelope types ([2c24af4](https://github.com/buchenberg/yaah/commit/2c24af4858778ece07cea425e5e46de7de4ed9f9))
* **docs:** restore envelope registry completeness guard ([e8ed56c](https://github.com/buchenberg/yaah/commit/e8ed56cca57754e3af94ba8144804b2695b5cb33))
* **docs:** scan every production envelope regardless of build tags ([f6a9a55](https://github.com/buchenberg/yaah/commit/f6a9a559e1886deb10e0a7c82d3f9b80f2d4c0f9))
* **docs:** scope envelope discovery to tagged production types ([3772a91](https://github.com/buchenberg/yaah/commit/3772a9146296007ab68c849198ca603a22373271))
* **errorclassify:** assert the swap attribution in the foreign-history case ([e57e67c](https://github.com/buchenberg/yaah/commit/e57e67ca71a5325a11e4172c01fabfb0b1045cea))
* **git-delta:** skip Unix mode assertions on Windows ([9079f16](https://github.com/buchenberg/yaah/commit/9079f169b9c2c9c2c61f076a36f7ccc213c8b6ba))
* **parity:** bound the closed-bead guard ([7cbc914](https://github.com/buchenberg/yaah/commit/7cbc91414f9a1420348e968452da419685dde73d))
* **parity:** pin landlock and winacl versions too ([ae62f9d](https://github.com/buchenberg/yaah/commit/ae62f9df57efef9734eec2dc210e2b7739cd3b8d))
* **proposal:** cover malformed mode parsing ([9ce7d7e](https://github.com/buchenberg/yaah/commit/9ce7d7efab6a7a8d445452735c7a7328652eecb7))
* **proposal:** cover the seal-failure decision under cancellation ([cc9b73f](https://github.com/buchenberg/yaah/commit/cc9b73fda4085d6ad286c7916c9d07aa784f42eb))
* **proposal:** exercise the seal-failure branch end to end ([b7a341d](https://github.com/buchenberg/yaah/commit/b7a341db9cd892ad4136766a5ff76dd7fc77c42d))
* **proposal:** exercise truncated conflict envelopes ([8811244](https://github.com/buchenberg/yaah/commit/8811244f34ebce53825635fd433832ec65089699))
* **runner:** cover the post-run degraded confinement fact ([c57ba35](https://github.com/buchenberg/yaah/commit/c57ba358ea451279d911527d2cdd2c340fe155ce))
* **tools:** gate parity-record wiring facts on the host like production does (yaah-voz1) ([6517452](https://github.com/buchenberg/yaah/commit/65174523f3d3d19a28b1ec3c18c4f5cab243bd59))
* **workspace:** actually pin the modeFromSandbox gate ([9587152](https://github.com/buchenberg/yaah/commit/958715246ae035e4c42a610105e1d682d0576cf1))
* **workspace:** read the symlink mode instead of assuming Linux's 0777 ([c6c477b](https://github.com/buchenberg/yaah/commit/c6c477bc539806c32fa483a0d1a825fa7a4ff630))
* **workspace:** skip the mode-fidelity assertion where modes do not exist ([03ae195](https://github.com/buchenberg/yaah/commit/03ae1953f0cab10e1fc1641ff3979406b3adb179))
* **worldinfo:** cover the jail-phrase producer, not just the renderer ([df122eb](https://github.com/buchenberg/yaah/commit/df122eb7df98040553a13184906b260b223601c7))

## [0.133.0](https://github.com/buchenberg/yaah/compare/v0.132.5...v0.133.0) (2026-11-04)


### Features

* kernel-first session deletion (retention wiring, yaah-1e6g) ([a4a9489](https://github.com/buchenberg/yaah/commit/a4a94899bc58984fb8a27736a74a367d945a92e3))


### Bug Fixes

* **agent:** address review round 2 — skipped-method rendering, nil-resp guard, adaptive neutrality ([ecfcf07](https://github.com/buchenberg/yaah/commit/ecfcf077df471be3f312bdf3a0204a696cd68dfb))
* **agent:** review fixes — no summary install over unchanged history; length reject on chunk/merge paths ([6612d17](https://github.com/buchenberg/yaah/commit/6612d1763aa56cfa4f0b272e4223d045bda2adf7))
* **agent:** tune compaction semantic engine per 2026-11 audit ([7bbb604](https://github.com/buchenberg/yaah/commit/7bbb604aa77e06ff5f4db3d70bcad450f131d364))
* review round 2 on retention wiring (yaah-1e6g) ([39ded62](https://github.com/buchenberg/yaah/commit/39ded622ff66a8bbc2f7a4751d0b08a7b9e78437))
* round-3 review findings (sweep guard, unknown-id normalization) ([02c0b13](https://github.com/buchenberg/yaah/commit/02c0b138ed02e267295f09483f6f9fcb910c7a70))

## [0.132.5](https://github.com/buchenberg/yaah/compare/v0.132.4...v0.132.5) (2026-11-04)


### Bug Fixes

* address CI and review feedback ([901a71a](https://github.com/buchenberg/yaah/commit/901a71a498a2540c4cb18138f17385cbbee65045))
* discover nested worktree roots in one ripgrep pass ([6eb3f5b](https://github.com/buchenberg/yaah/commit/6eb3f5b4e8d36db8ef655b57c73c7bb8ca8299ca))
* distinguish submodules, handle POSIX root, fail open to native ([bfb41db](https://github.com/buchenberg/yaah/commit/bfb41db9760fb00ece73d42a7bdb767c6a603737))
* fail open for relocated git dirs ([155b3ff](https://github.com/buchenberg/yaah/commit/155b3ff732483ab0ac785530e9a757980fa581c9))
* filter nested-worktree ripgrep results ([2577e7c](https://github.com/buchenberg/yaah/commit/2577e7c6f7d3f51d0dc5e07a61f1b7624f85f7c0))
* handle relocated git dir and .git-suffixed worktree ids ([0ba51ba](https://github.com/buchenberg/yaah/commit/0ba51ba005b415ef9cc2ece9fc0cc6c39c5f5433))
* informative pruning, search skips, actionable write refusals ([e8b4815](https://github.com/buchenberg/yaah/commit/e8b48151b5da3c7ed106790dce6461a3d08e6141))
* informative pruning, search skips, actionable write refusals ([e311ff5](https://github.com/buchenberg/yaah/commit/e311ff5c0f6c6737163e59ce0cac81bf0aac3232))
* locate gitdir admin dir under the .git component ([a8256a6](https://github.com/buchenberg/yaah/commit/a8256a6f58356b3ee169af34f79f3a262e54d50f))
* parse gitdir component instead of substring match ([3ff6e49](https://github.com/buchenberg/yaah/commit/3ff6e499ba9df2bb9110c23172fdb6f5a8694917))
* reject submodule gitdirs whose path contains worktrees ([f9323ef](https://github.com/buchenberg/yaah/commit/f9323ef0e91821e4174beb4b6ba30a675d65b0b8))

## [0.132.4](https://github.com/buchenberg/yaah/compare/v0.132.3...v0.132.4) (2026-11-04)


### Bug Fixes

* **agent:** persist swap state on the client; drop the dead signature predicate ([5f49b8d](https://github.com/buchenberg/yaah/commit/5f49b8dfe97ad16a33aaf5b6ad2fa68a82227abb))
* **agent:** repair the duplicated heartbeatInterval from the helper insertion ([49f81b3](https://github.com/buchenberg/yaah/commit/49f81b36c44c3116e2feb8e31b22fc1bc2b9e0e2))
* **agent:** review fixes — doc-comment attachment, signature-provenance doc, softened attribution ([2c376c6](https://github.com/buchenberg/yaah/commit/2c376c687a6b9059968b7197d194c5344f7bdd37))
* **agent:** swap provenance on the credential-rotation path too; persistence test ([8b615c8](https://github.com/buchenberg/yaah/commit/8b615c84cfbe2996fbf4b86488f571465e80a546))
* **errorclassify:** accurate advice for thinking-replay on swapped-in providers (yaah-31j) ([49f5482](https://github.com/buchenberg/yaah/commit/49f5482b9a5dbce5aa77141fcf5aa0471016bfe0))
* **errorclassify:** accurate advice for thinking-replay on swapped-in providers (yaah-31j) ([10b7cc8](https://github.com/buchenberg/yaah/commit/10b7cc894907d4b81a68cb2753d59cc1de27db6d))
* **errorclassify:** discriminate the replay cases by swap state, not signatures ([41f7dfa](https://github.com/buchenberg/yaah/commit/41f7dfa76ce02a408f8604458d282b1ed3b33f7b))


### Tests

* **agent:** cover the credential-rotation swap path for persisted attribution ([17f411c](https://github.com/buchenberg/yaah/commit/17f411c319f24f8913e52b798f8e9521b962c6c8))
* **agent:** make the rotation fixture's 401 typed ([c4a6fd3](https://github.com/buchenberg/yaah/commit/c4a6fd3cedd5750640ce4b488cab4b8b2a36e276))
* **errorclassify:** assert the swap attribution in the foreign-history case ([e57e67c](https://github.com/buchenberg/yaah/commit/e57e67ca71a5325a11e4172c01fabfb0b1045cea))

## [0.132.3](https://github.com/buchenberg/yaah/compare/v0.132.2...v0.132.3) (2026-11-04)


### Bug Fixes

* **errorclassify:** drop yields to overflow remedies on status 0 too ([1fc81c4](https://github.com/buchenberg/yaah/commit/1fc81c45c2549f1389f70116d66bbffe4091bd06))
* **errorclassify:** scope the overflow yield to 400 only ([c7a7422](https://github.com/buchenberg/yaah/commit/c7a74228d25ee35e66997f0bf051e62590795362))
* **errorclassify:** strip response_format on 422 extra_forbidden rejections (yaah-n7k) ([6529b89](https://github.com/buchenberg/yaah/commit/6529b8994375b34eb64c806a03bc09e52ab68477))
* **errorclassify:** strip response_format on 422 extra_forbidden rejections (yaah-n7k) ([2271b01](https://github.com/buchenberg/yaah/commit/2271b016d87f7e078d41efb12f7ebd2212799ca5))
* **errorclassify:** tighten response_format patterns per review ([1299c2e](https://github.com/buchenberg/yaah/commit/1299c2ecc3f6634522997e9c19344bf0ece379dc))

## [0.132.2](https://github.com/buchenberg/yaah/compare/v0.132.1...v0.132.2) (2026-11-04)


### Bug Fixes

* **dispatch:** review fixes — in-flight entries keyed in kernel scope-ID form, worktree-lane mark balanced on every return path ([6c6fcb2](https://github.com/buchenberg/yaah/commit/6c6fcb2c097f4f32afff1a6c46fd4831894b83f8))
* **dispatch:** review fixes for the scope-leak work (yaah-95ri.6) ([e56edea](https://github.com/buchenberg/yaah/commit/e56edeae5edb1a798fcd88a215d0874677d850c8))


### Documentation

* sweep stale gitsandbox references after the wrapper retirement ([ead34c2](https://github.com/buchenberg/yaah/commit/ead34c233a8040cb64240442ec68e31b7521bf49))

## [0.132.1](https://github.com/buchenberg/yaah/compare/v0.132.0...v0.132.1) (2026-11-04)


### Bug Fixes

* **dispatch:** reap stale dispatch scopes, cap active dispatches (yaah-95ri.4) ([6176686](https://github.com/buchenberg/yaah/commit/6176686cfcbd9315b52c03a870a084762b6598ae))
* **dispatch:** reap stale dispatch scopes, cap active dispatches (yaah-95ri.4) ([d0cff89](https://github.com/buchenberg/yaah/commit/d0cff89086bb14a4d72027536592a7df13c01004))

## [0.132.0](https://github.com/buchenberg/yaah/compare/v0.131.2...v0.132.0) (2026-11-03)


### Features

* **bench:** add a two-task long-horizon suite ([12a2d5d](https://github.com/buchenberg/yaah/commit/12a2d5d707f7bbcd8d3dce01efaa03f01faac1e0))

## [0.131.2](https://github.com/buchenberg/yaah/compare/v0.131.1...v0.131.2) (2026-11-03)


### Bug Fixes

* **workspace:** respect .gitignore in the container copy-in (yaah-f19x) ([ea73521](https://github.com/buchenberg/yaah/commit/ea735214f9905c4de1cd2af5745d4c8d3472c225))

## [0.131.1](https://github.com/buchenberg/yaah/compare/v0.131.0...v0.131.1) (2026-11-03)


### Bug Fixes

* **agent:** arm stuck-child watchdog at world readiness, distinct startup verdict (yaah-95ri.2, yaah-95ri.3) ([df88db3](https://github.com/buchenberg/yaah/commit/df88db36a2972de3d7e97cd9e7ceb1e0e25db6ff))
* **agent:** close review findings on the stuck-child watchdog (yaah-95ri.2, yaah-95ri.3) ([692035d](https://github.com/buchenberg/yaah/commit/692035dee176eefe54c06b48653ff1742099b8af))
* dispatch friction P1s — watchdog arming, startup verdict, availability single-source (yaah-voz1, yaah-95ri.2, yaah-95ri.3) ([2c700ab](https://github.com/buchenberg/yaah/commit/2c700aba64a650a51887c0a36ea22910ebc7154f))
* **worldinfo:** single-source the dispatch-world availability policy (yaah-voz1) ([6374dd6](https://github.com/buchenberg/yaah/commit/6374dd60144347bb1233854090654f9f372eee33))


### Tests

* **tools:** gate parity-record wiring facts on the host like production does (yaah-voz1) ([6517452](https://github.com/buchenberg/yaah/commit/65174523f3d3d19a28b1ec3c18c4f5cab243bd59))

## [0.131.0](https://github.com/buchenberg/yaah/compare/v0.130.3...v0.131.0) (2026-11-03)


### Features

* **tui:** containment/paddock split with resolution and backend identity ([#754](https://github.com/buchenberg/yaah/issues/754)) ([2661b7c](https://github.com/buchenberg/yaah/commit/2661b7c54ec08bf339cbba6403833ff71ab0f131))

## [0.130.3](https://github.com/buchenberg/yaah/compare/v0.130.2...v0.130.3) (2026-11-03)


### Bug Fixes

* **resume:** restore persisted token usage across sessions ([#750](https://github.com/buchenberg/yaah/issues/750)) ([dc7f872](https://github.com/buchenberg/yaah/commit/dc7f8724b50351cf907e4ee6cf9e74691360e4b5))

## [0.130.2](https://github.com/buchenberg/yaah/compare/v0.130.1...v0.130.2) (2026-11-03)


### Bug Fixes

* **pipeline:** catch paraphrased intent loops before the acting turn ([#749](https://github.com/buchenberg/yaah/issues/749)) ([3c56e28](https://github.com/buchenberg/yaah/commit/3c56e288a5a8e45c49cc1469888e3fb02d2ef3f9))

## [0.130.1](https://github.com/buchenberg/yaah/compare/v0.130.0...v0.130.1) (2026-11-03)


### Bug Fixes

* **providers:** strip reasoning_content on 422 extra_forbidden ([#747](https://github.com/buchenberg/yaah/issues/747)) ([3927cc5](https://github.com/buchenberg/yaah/commit/3927cc516ca98dbc901f133f9ab022302b640814))

## [0.130.0](https://github.com/buchenberg/yaah/compare/v0.129.6...v0.130.0) (2026-11-02)


### Features

* **tui:** info pane usage split and World dissolve (yaah-aq70) ([#745](https://github.com/buchenberg/yaah/issues/745)) ([5d7932e](https://github.com/buchenberg/yaah/commit/5d7932ea296c34daf9751bd14ac30806d7b4fb4d))

## [0.129.6](https://github.com/buchenberg/yaah/compare/v0.129.5...v0.129.6) (2026-11-02)


### Bug Fixes

* **control,acp:** chain the run context through every wait, deny on cancel ([c9023a9](https://github.com/buchenberg/yaah/commit/c9023a91c882a04703083fd7bdc588fff41c3393))
* **control:** chain the run context into the approval and question waits ([46837a1](https://github.com/buchenberg/yaah/commit/46837a1d508463425a7f774ce7ad89e636280820))
* **tools:** address review findings on the containment downgrade ([8f93a9c](https://github.com/buchenberg/yaah/commit/8f93a9c01cb7379e58f3deb42b3381eb9f6aff36))
* **tools:** let containment:auto degrade when the jail probe fails (yaah-1tkp.2) ([41924ff](https://github.com/buchenberg/yaah/commit/41924ff4746513b9c153fd19acdf7cb48a9a2a6a))
* **tools:** stop re-attempting confinement once a downgrade is recorded ([de2d9f8](https://github.com/buchenberg/yaah/commit/de2d9f80de06e83c7afecdcd90125869f335294e))


### Documentation

* **tools:** correct the downgrade short-circuit rationale and test placement ([4d5e686](https://github.com/buchenberg/yaah/commit/4d5e6868e3de05042882de0a001eda50a61b148c))


### Tests

* **acp:** cover the elicitation context preference ([89174eb](https://github.com/buchenberg/yaah/commit/89174ebaf36485e4e31753a28dfe0978f6bc1803))
* **acp:** pin the nil-caller-context fallback with a turn cancel ([218f208](https://github.com/buchenberg/yaah/commit/218f2080b89dfd1b2b07deae0d694ee57a3b248d))
* **runner:** cover the post-run degraded confinement fact ([c57ba35](https://github.com/buchenberg/yaah/commit/c57ba358ea451279d911527d2cdd2c340fe155ce))

## [0.129.5](https://github.com/buchenberg/yaah/compare/v0.129.4...v0.129.5) (2026-11-02)


### Bug Fixes

* **control:** bind prompt teardown at send, honor a raced answer ([b8f1539](https://github.com/buchenberg/yaah/commit/b8f1539560d4399d2f6ee9777ad4091cb36872b5))
* **control:** give the TUI surface its own short delivery bound ([967a548](https://github.com/buchenberg/yaah/commit/967a5481eaac1ef6b6c63ad530a7b26910a0c459))
* **models:** end the warm loop on a settled retry, and run it for the web too ([6840f71](https://github.com/buchenberg/yaah/commit/6840f718f820ef87be7bac20d5cb7b1643bdd3bf))


### Code Refactoring

* **control:** one shared control-plane bridge for question/approval/model-catalog ([ce6675d](https://github.com/buchenberg/yaah/commit/ce6675d8eb382aa82bc51975e9dcfdeee50026f1))
* **control:** one shared control-plane bridge for question/approval/model-catalog ([cb1d28a](https://github.com/buchenberg/yaah/commit/cb1d28ae9a2c691504c1f4622b3cec7a6c4ea404))

## [0.129.4](https://github.com/buchenberg/yaah/compare/v0.129.3...v0.129.4) (2026-11-02)


### Bug Fixes

* **plan:** close the argument-position escapes left by [#732](https://github.com/buchenberg/yaah/issues/732) ([b485984](https://github.com/buchenberg/yaah/commit/b485984afef7a42a64572ac270030278a72b0947))
* **plan:** close the argument-position escapes left by [#732](https://github.com/buchenberg/yaah/issues/732) ([7b23784](https://github.com/buchenberg/yaah/commit/7b2378432fa4f816d06852ff84abcb5c86baba7b))
* **plan:** stop --sort/--format/--ignore-case passing as listings ([e7b5478](https://github.com/buchenberg/yaah/commit/e7b547844b6b4932e6d1a6c16807c2e9de731547))

## [0.129.3](https://github.com/buchenberg/yaah/compare/v0.129.2...v0.129.3) (2026-11-02)


### Bug Fixes

* address remaining review findings (persistence, no-op switch, sandbox order, parity) ([958beaf](https://github.com/buchenberg/yaah/commit/958beafd041b067fe982131734143d5399394841))

## [0.129.2](https://github.com/buchenberg/yaah/compare/v0.129.1...v0.129.2) (2026-11-02)


### Bug Fixes

* close plan-mode mutating escapes (review follow-ups) ([2e4e72f](https://github.com/buchenberg/yaah/commit/2e4e72f14f21960bbb66b5ccad28da750e31bf58))

## [0.129.1](https://github.com/buchenberg/yaah/compare/v0.129.0...v0.129.1) (2026-11-02)


### Code Refactoring

* decompose newAgentSessionWithOptions into staged constructors ([68ff4bb](https://github.com/buchenberg/yaah/commit/68ff4bb9044e5f0642ecffb26f14aaf8a7976b12))

## [0.129.0](https://github.com/buchenberg/yaah/compare/v0.128.0...v0.129.0) (2026-11-02)


### Features

* persist session mode across resume ([3aa3f01](https://github.com/buchenberg/yaah/commit/3aa3f0188419c2a5e7cd1327d8ef6ec80f22b60e))

## [0.128.0](https://github.com/buchenberg/yaah/compare/v0.127.1...v0.128.0) (2026-11-02)


### Features

* symmetric mode directive + in-band mode switch notices ([b54d763](https://github.com/buchenberg/yaah/commit/b54d7635003e7a46f467ccaa8881f767633c780f))
* widen plan mode to the inspection set (admit plan, git, staticcheck) ([1c9d138](https://github.com/buchenberg/yaah/commit/1c9d138cbe899c96c0a9ca03bdb14c76a0cc84c4))


### Bug Fixes

* **acp:** use platform shell in late-terminal-create test ([e46953d](https://github.com/buchenberg/yaah/commit/e46953d986049a6f2022b67f13f31e0ed1f8df7a))

## [0.127.1](https://github.com/buchenberg/yaah/compare/v0.127.0...v0.127.1) (2026-11-01)


### Bug Fixes

* **serve:** gate headless prompts and refuse mid-turn compaction ([c5e154a](https://github.com/buchenberg/yaah/commit/c5e154a7bc6f28740829b71443426b8e0f0d39b3))
* **tui:** serialize compaction with runs and reconcile the persist cursor ([d00a701](https://github.com/buchenberg/yaah/commit/d00a701e03fda0f34eaed728a3c865289ec3c9de))
* **tui:** serialize prompt runs so a mid-turn Enter cannot fork session history ([3d17696](https://github.com/buchenberg/yaah/commit/3d176960b195ed1feeb31991a4ffb83d2aaf3920))

## [0.127.0](https://github.com/buchenberg/yaah/compare/v0.126.0...v0.127.0) (2026-11-01)


### Features

* **acp:** bridge client filesystem and terminal capabilities ([cdcee64](https://github.com/buchenberg/yaah/commit/cdcee64655fbed9b8c5cff76a32dfbbe12d19ccf))
* **acp:** bridge client filesystem and terminal capabilities ([dd54214](https://github.com/buchenberg/yaah/commit/dd54214610183ff7aa9b6b91b667fa402733f9bf))


### Bug Fixes

* **acp:** close remaining client workspace gaps ([ec52e67](https://github.com/buchenberg/yaah/commit/ec52e6798292d56f372e90365a84ea395361095f))
* **acp:** harden client workspace bridge ([bae9cc8](https://github.com/buchenberg/yaah/commit/bae9cc863ddd7dcc9cafd5ccbb67fecf2355a409))


### Tests

* **acp:** canonicalize temporary workspace paths ([bf56864](https://github.com/buchenberg/yaah/commit/bf568641c33f472dd0a147a662801ae35555e048))

## [0.126.0](https://github.com/buchenberg/yaah/compare/v0.125.0...v0.126.0) (2026-11-01)


### Features

* **acp:** expose mode as a config option and add UI switches ([0f786bf](https://github.com/buchenberg/yaah/commit/0f786bfacc13e5617c933c8ed36d0427aaf767c8))
* **acp:** expose mode as a config option and add UI switches ([1f5304b](https://github.com/buchenberg/yaah/commit/1f5304b163552cceadd28c3a84275dd086c17174))


### Bug Fixes

* **ui:** render session mode and correct config-option docs ([4304f7d](https://github.com/buchenberg/yaah/commit/4304f7d74c998e479b9a56310dc5497ac08eff7e))


### Code Refactoring

* **acp:** drop the legacy modes field ([c5e0554](https://github.com/buchenberg/yaah/commit/c5e0554b3ccef903d2b57982d2a44a4443d921dd))


### Documentation

* **acp:** remove stale modes references ([34c3a3b](https://github.com/buchenberg/yaah/commit/34c3a3ba903257311a5d74dcb4b1d40eb81b06eb))

## [0.125.0](https://github.com/buchenberg/yaah/compare/v0.124.1...v0.125.0) (2026-11-01)


### Features

* **acp:** add command palette, structured subagents, and auth logout ([ac39743](https://github.com/buchenberg/yaah/commit/ac39743db996aa006eab93336738442f5be7a758))
* **acp:** command palette, structured subagents, and auth logout ([efa3d34](https://github.com/buchenberg/yaah/commit/efa3d34b8125f3303d8650a530da309b6530e5d4))


### Bug Fixes

* **acp:** address tier-3 review findings ([3bcded0](https://github.com/buchenberg/yaah/commit/3bcded07d56ac0853d0d872dea0267eb4aa689e0))
* **acp:** answer batches per request and harden fallback ids ([bfa4bcc](https://github.com/buchenberg/yaah/commit/bfa4bcc39cd7106d0721e70d2729b011c6145e62))
* **acp:** keep unwired list/delete method-not-found ([ebb734a](https://github.com/buchenberg/yaah/commit/ebb734abd2fd30da20127ecec5702afc1e0276dd))


### Tests

* **acp:** cover batch dispatch and document availability errors ([8336011](https://github.com/buchenberg/yaah/commit/83360119206fa597a584d8d1cec72f4587f20f7a))
* **acp:** remove obsolete single-message batch assertion ([edddabc](https://github.com/buchenberg/yaah/commit/edddabcbd1b323212499a2a063d1d6b5a0a6b82a))

## [0.124.1](https://github.com/buchenberg/yaah/compare/v0.124.0...v0.124.1) (2026-11-01)


### Tests

* **acp:** add direct unit coverage and split the server ([7a69a0f](https://github.com/buchenberg/yaah/commit/7a69a0fb406002eae99f17aa84e00e39e66fb123))

## [0.124.0](https://github.com/buchenberg/yaah/compare/v0.123.0...v0.124.0) (2026-11-01)


### Features

* **acp:** add plan/build modes and reject dropped media ([44e246b](https://github.com/buchenberg/yaah/commit/44e246b63ba34c8f5a1f833f5813452f82627537))
* **acp:** add plan/build modes and reject dropped media ([c3bda44](https://github.com/buchenberg/yaah/commit/c3bda44bbd9f6aeb8a05b3313229073b30106340))


### Bug Fixes

* **acp:** enforce plan mode at execution and harden modes ([69d6bf7](https://github.com/buchenberg/yaah/commit/69d6bf7fa9983e3fa20b46ae2d4d0f9d31e50eee))
* **agent:** enforce every non-full tool level at dispatch ([bc4c54d](https://github.com/buchenberg/yaah/commit/bc4c54d4d59e02cb6c416eccc93972d3f2a7ff61))


### Tests

* **agent:** separate sub-agent tool-level gate coverage ([ab4110d](https://github.com/buchenberg/yaah/commit/ab4110dc9a3605d00c9abb8677c716bd8c3a614e))

## [0.123.0](https://github.com/buchenberg/yaah/compare/v0.122.0...v0.123.0) (2026-11-01)


### Features

* **conflict:** aggregate conflict evidence for prevention ([5aa289f](https://github.com/buchenberg/yaah/commit/5aa289f4f35c855e79c41333425b09d5db72fbda))

## [0.122.0](https://github.com/buchenberg/yaah/compare/v0.121.0...v0.122.0) (2026-11-01)


### Features

* **proposal:** add conflict views and explicit three-way apply ([8c171df](https://github.com/buchenberg/yaah/commit/8c171dfda340fcfb8ed1aac110a68d30a5b161d5))
* **proposal:** add conflict views and explicit three-way apply ([bdbf2ce](https://github.com/buchenberg/yaah/commit/bdbf2ced7704c43d7e6c2622e156326fca06035f))


### Bug Fixes

* **conflict:** address evidence tracker review feedback ([a4ca629](https://github.com/buchenberg/yaah/commit/a4ca6296633a74168877f907b9802cb7f94d34bd))
* **conflict:** harden shell and snapshot evidence ([f0cc716](https://github.com/buchenberg/yaah/commit/f0cc71637e25c126bc226ac657377f71bd10c34e))
* **conflict:** keep unknown snapshots as unverified evidence ([bfccb19](https://github.com/buchenberg/yaah/commit/bfccb1909d47e68c12302153618337ddf6f13637))
* **conflict:** record evidence-backed execution conflicts ([b1435f0](https://github.com/buchenberg/yaah/commit/b1435f0d659ac362939dc5b9be60e9ac7436ae30))
* **conflict:** record evidence-backed execution conflicts ([c18e94c](https://github.com/buchenberg/yaah/commit/c18e94c8602d3d5cef6202a9f3451299655a2259))
* **proposal:** align conflict resolution edge handling ([e3efa45](https://github.com/buchenberg/yaah/commit/e3efa45305396a2b2e6ba84c5f005d92530fd715))
* **proposal:** harden conflict resolution review findings ([2c0931b](https://github.com/buchenberg/yaah/commit/2c0931b946fc29ddaf0d1144e67995b9cc9778b7))
* **proposal:** tighten conflict resolution edges ([aba4628](https://github.com/buchenberg/yaah/commit/aba4628cfa9e6222b08ca0b859a10d48c7bddb76))


### Documentation

* **conflict:** decline preventive path claims for now ([73f53c3](https://github.com/buchenberg/yaah/commit/73f53c32829f53004236b16d9ccc41028c91bda1))
* **conflict:** decline preventive path claims for now ([c692809](https://github.com/buchenberg/yaah/commit/c692809f7deeb8978904b704bce34e7316aca038))
* **conflict:** schedule conflict aggregation before prevention ([e2d0fd1](https://github.com/buchenberg/yaah/commit/e2d0fd1e10fbd7882288f4128b8876123277c0be))


### Tests

* **proposal:** cover malformed mode parsing ([9ce7d7e](https://github.com/buchenberg/yaah/commit/9ce7d7efab6a7a8d445452735c7a7328652eecb7))

## [0.121.0](https://github.com/buchenberg/yaah/compare/v0.120.2...v0.121.0) (2026-11-01)


### Features

* **memory:** keep one-shot recall when the store has something to recall ([c8a453a](https://github.com/buchenberg/yaah/commit/c8a453a26c0cc37e05b8b91bd116c3e389c4fd27))
* **memory:** keep one-shot recall when the store has something to recall ([101d889](https://github.com/buchenberg/yaah/commit/101d8898bfc75b90ef46f2947d8e9bf47ac28214))
* **proposal:** add typed content-aware conflicts ([ac29b32](https://github.com/buchenberg/yaah/commit/ac29b32535a59016ce588c5041ad5e0ceb4448e8))
* **proposal:** add typed content-aware conflicts ([142b03b](https://github.com/buchenberg/yaah/commit/142b03b91800d01a6c6041f44ee9a06b8359f620))


### Bug Fixes

* **memory:** count messages, not session rows, and stop asserting a reason ([26f8a72](https://github.com/buchenberg/yaah/commit/26f8a72de24322b88219d965bfdb999f62aa674f))
* **proposal:** bound and preserve conflict inspection ([3973c47](https://github.com/buchenberg/yaah/commit/3973c4757997f0a402156b0e9ae038bbc134478b))


### Documentation

* **proposal:** align duplicate comments with emitted view ([2a7297c](https://github.com/buchenberg/yaah/commit/2a7297cf4311ccfa5a3713ff9577274dfd99abbb))

## [0.120.2](https://github.com/buchenberg/yaah/compare/v0.120.1...v0.120.2) (2026-10-31)


### Bug Fixes

* **prompts:** stop hard-naming go_outline in the batching rule ([0abaf09](https://github.com/buchenberg/yaah/commit/0abaf09018f263f51c8b9530fc507635a5c5607e))
* **proposal:** address conflict review feedback ([efc4e79](https://github.com/buchenberg/yaah/commit/efc4e793c701995a80a68bf9cfe54fb4ea864b4a))
* **proposal:** harden conflict envelope handling ([e4bad6f](https://github.com/buchenberg/yaah/commit/e4bad6f5752ce314390d3c69ceee2bd14e461615))
* **proposal:** surface path overlaps and parent drift ([8a90466](https://github.com/buchenberg/yaah/commit/8a90466fb4c46c86e98ed1da5212b502058a46ae))
* **proposal:** surface path overlaps and parent drift ([88fdd07](https://github.com/buchenberg/yaah/commit/88fdd076c24a767bdd86cf88809bd12b1cc5dbc9))
* **tools:** derive the memory-prompt gate from the registry, not intent ([258d5ad](https://github.com/buchenberg/yaah/commit/258d5ad03f28b92896b1726cebb3337de004917e))
* **tools:** drop the append loop staticcheck flagged in the memory gate ([8098589](https://github.com/buchenberg/yaah/commit/809858974203d45bfcf401cc6fdaf799808899da))


### Performance Improvements

* **tools:** gate unusable tools out of the main-session registry ([3024033](https://github.com/buchenberg/yaah/commit/30240331ab09207ef8a1d6b13cfc3e9e935dc908))
* **tools:** gate unusable tools out of the main-session registry ([b0bc407](https://github.com/buchenberg/yaah/commit/b0bc407d9951a0f91f42b2953dc88500778f80d9))


### Documentation

* **bench:** fix cross-references and a two-run citation ([6d36d30](https://github.com/buchenberg/yaah/commit/6d36d3094f03a732455db50ef3e99552b5707515))
* **bench:** name the commit the gated runs actually reproduce from ([8e7b4a4](https://github.com/buchenberg/yaah/commit/8e7b4a42fce2f356612be4c446278c4c01780385))
* **bench:** one results table, with the narrative moved to HISTORY ([fad7271](https://github.com/buchenberg/yaah/commit/fad7271906d2671f287f900b8f8d740fa195969a))


### Tests

* **proposal:** exercise truncated conflict envelopes ([8811244](https://github.com/buchenberg/yaah/commit/8811244f34ebce53825635fd433832ec65089699))

## [0.120.1](https://github.com/buchenberg/yaah/compare/v0.120.0...v0.120.1) (2026-10-31)


### Documentation

* **parity:** publish the full Shepherd scorecard and owner map ([440b8e1](https://github.com/buchenberg/yaah/commit/440b8e1805acc83789814ee7f1eb0006df2a3964))
* **parity:** publish the full Shepherd scorecard and owner map ([944b155](https://github.com/buchenberg/yaah/commit/944b155ac0ee1f472b4272d12f01aca7ec96023a))
* **parity:** tighten the scorecard guard and record the mode decision ([a8a1abd](https://github.com/buchenberg/yaah/commit/a8a1abdeed792ec41c7f2485b35e73b572b115c5))


### Tests

* **parity:** bound the closed-bead guard ([7cbc914](https://github.com/buchenberg/yaah/commit/7cbc91414f9a1420348e968452da419685dde73d))

## [0.120.0](https://github.com/buchenberg/yaah/compare/v0.119.4...v0.120.0) (2026-10-31)


### Features

* **dispatch:** lower grants and network onto container worlds ([d45e15b](https://github.com/buchenberg/yaah/commit/d45e15b634b3f751522d27aa75db1b82186a338e))


### Bug Fixes

* **dispatch:** close container authority review gaps ([291822e](https://github.com/buchenberg/yaah/commit/291822e97a5d4f7f652ba405e9c558e204bb644d))
* **dispatch:** enforce the documented authority invariants ([a9b4abe](https://github.com/buchenberg/yaah/commit/a9b4abe0d80fc73ff533dbcca96a91b7ee1c8591))


### Tests

* **dispatch:** fail the live shaped case on teardown caveats ([e396bc4](https://github.com/buchenberg/yaah/commit/e396bc4e82243738b06682024267f1f86c0e993a))

## [0.119.4](https://github.com/buchenberg/yaah/compare/v0.119.3...v0.119.4) (2026-10-31)


### Bug Fixes

* **runner:** give each dispatch a unique sub-agent scope key ([9d1f870](https://github.com/buchenberg/yaah/commit/9d1f870fb9f1201efd870123ed49cacdf1ccc12f))
* **runner:** give each dispatch a unique sub-agent scope key ([e5ff754](https://github.com/buchenberg/yaah/commit/e5ff754f10af7dc0454bd6b76c097009c4817fc0))
* **runner:** key dispatch scopes by crypto/rand, not the clock ([6437ad7](https://github.com/buchenberg/yaah/commit/6437ad7028be0256f7ecfb06e36e856939be5c18))

## [0.119.3](https://github.com/buchenberg/yaah/compare/v0.119.2...v0.119.3) (2026-10-30)


### Bug Fixes

* **update:** age-gate swap-script cleanup and report pending state only when acting ([ad95d12](https://github.com/buchenberg/yaah/commit/ad95d12bc4950792c3db08a5619ad36cecd55bba))
* **update:** derive the script lifetime constants and keep the offline pending signal ([c673621](https://github.com/buchenberg/yaah/commit/c67362184c5e455af1f84be0b48fd4b8d36dc5da))
* **update:** retry the Windows swap and report the real outcome ([1c84fd3](https://github.com/buchenberg/yaah/commit/1c84fd3a39fb12bc09c4e20cdc4ae2af64e95878))
* **update:** retry the Windows swap and report the real outcome ([3120aa7](https://github.com/buchenberg/yaah/commit/3120aa7ad7a87aa8ccee8c931661795c2707f653))
* **update:** share install-dir resolution, serialize swap scripts, cover the script in CI ([34a97e3](https://github.com/buchenberg/yaah/commit/34a97e359c2fb5dd7f6650a5b689521a602ea2bc))

## [0.119.2](https://github.com/buchenberg/yaah/compare/v0.119.1...v0.119.2) (2026-10-30)


### Bug Fixes

* **sandbox:** omit host-network tools in container dispatches ([1372ae9](https://github.com/buchenberg/yaah/commit/1372ae9165a4226cfb68f8b02aab20dd02ffe4f2))
* **sandbox:** omit host-network tools in container dispatches ([87d4acd](https://github.com/buchenberg/yaah/commit/87d4acde50efe5d75a17c70c94ad1fa356f18f21))


### Documentation

* describe container-lane tool omission and pin sandbox mode ([673187d](https://github.com/buchenberg/yaah/commit/673187d9da04b8dde2497b80ae4d7e8c90c7be41))
* reconcile documentation drift and add inventory gates ([c3153ab](https://github.com/buchenberg/yaah/commit/c3153ab92d0fb39a245a2caf7710058a62a85ec8))
* reconcile documentation drift and add inventory gates ([a7f8d11](https://github.com/buchenberg/yaah/commit/a7f8d1192f30230588d79df3573e8eea5f7f418c))


### Tests

* **docs:** harden inventory gates against formatting and local dirs ([68ad1f0](https://github.com/buchenberg/yaah/commit/68ad1f02b5b642602652da38152aa3b2220a310f))
* **docs:** keep the deferral walk root traversable ([e9feb38](https://github.com/buchenberg/yaah/commit/e9feb3865139e57fb31574b1845c81ba82d2a910))

## [0.119.1](https://github.com/buchenberg/yaah/compare/v0.119.0...v0.119.1) (2026-10-30)


### Bug Fixes

* **sandboxfake:** enforce the workspace root boundary in relPath ([b57508b](https://github.com/buchenberg/yaah/commit/b57508b8dcb05f08a1a30c35fc4ba416185bd770))


### Tests

* **docs:** avoid deprecated parser.ParseDir ([d4ae67c](https://github.com/buchenberg/yaah/commit/d4ae67c10f2396a4b4e5bebfdd237502aa81eccc))
* **docs:** gate result-envelope field disclosure ([9d2df35](https://github.com/buchenberg/yaah/commit/9d2df35bb76cb7fcc8ee08095002372d6e0ec4fd))
* **docs:** gate result-envelope field disclosure ([8c78cb2](https://github.com/buchenberg/yaah/commit/8c78cb22d40cc30d4b5ba08f3faa5a0c1b95a22d))
* **docs:** honor build constraints in envelope discovery ([5296cc8](https://github.com/buchenberg/yaah/commit/5296cc8d490aa681f07a0410935bb6fbdfd93208))
* **docs:** keep result-envelope registry explicit ([a089c07](https://github.com/buchenberg/yaah/commit/a089c07f1d418511539c2bee99fde78b3770bd34))
* **docs:** name result envelopes by convention ([ee92a19](https://github.com/buchenberg/yaah/commit/ee92a19466078e7b7b66c4026b01559bc794f777))
* **docs:** require code-formatted fields and cover new envelope types ([2c24af4](https://github.com/buchenberg/yaah/commit/2c24af4858778ece07cea425e5e46de7de4ed9f9))
* **docs:** restore envelope registry completeness guard ([e8ed56c](https://github.com/buchenberg/yaah/commit/e8ed56cca57754e3af94ba8144804b2695b5cb33))
* **docs:** scan every production envelope regardless of build tags ([f6a9a55](https://github.com/buchenberg/yaah/commit/f6a9a559e1886deb10e0a7c82d3f9b80f2d4c0f9))
* **docs:** scope envelope discovery to tagged production types ([3772a91](https://github.com/buchenberg/yaah/commit/3772a9146296007ab68c849198ca603a22373271))

## [0.119.0](https://github.com/buchenberg/yaah/compare/v0.118.3...v0.119.0) (2026-10-30)


### Features

* **container:** seal proposals from the snapshot change set ([6d04730](https://github.com/buchenberg/yaah/commit/6d04730eb57cec080d4acb42ea4a5c749c91dc87))


### Bug Fixes

* **container:** address snapshot seal review findings ([907d7cd](https://github.com/buchenberg/yaah/commit/907d7cdfd65d16a5884f3495fae1410ca220dbe5))
* **container:** keep snapshot review when directories change ([774aaa5](https://github.com/buchenberg/yaah/commit/774aaa5b6a4174a486b9c1cda329fc26f623d3db))


### Documentation

* **prompts:** align container-lane and supervisor guidance ([871b229](https://github.com/buchenberg/yaah/commit/871b229ba8f6d61c3be11ccefae5c368869cb8cf))
* **prompts:** align container-lane and supervisor guidance ([75891ec](https://github.com/buchenberg/yaah/commit/75891ec0ec1bdf104393e9e57d31633f89a3e774))
* **prompts:** condition apply_out guidance on tool availability ([1e04180](https://github.com/buchenberg/yaah/commit/1e04180ebe08d19c055d1099910871dbf40c8976))
* **prompts:** tighten envelope provenance and lane wording ([2050688](https://github.com/buchenberg/yaah/commit/2050688275c4f0b8221469a530e7fcce1632b4fb))

## [0.118.3](https://github.com/buchenberg/yaah/compare/v0.118.2...v0.118.3) (2026-10-30)


### Documentation

* clarify the three-way output note ([acd539e](https://github.com/buchenberg/yaah/commit/acd539e6bd8a5c88987b311f63e8ca058cf4203c))
* keep three-way output columns comparable ([06f73d5](https://github.com/buchenberg/yaah/commit/06f73d570113848a3fe4c715c4309bd81772cca9))

## [0.118.2](https://github.com/buchenberg/yaah/compare/v0.118.1...v0.118.2) (2026-10-30)


### Documentation

* record evidence-guard live recapture and threshold evidence ([8eb063f](https://github.com/buchenberg/yaah/commit/8eb063ff5d805dd18a5fdea3836becceb6569941))
* record evidence-guard live recapture and threshold evidence ([0fca251](https://github.com/buchenberg/yaah/commit/0fca2517e3b66e1af30e25b186e4b31810af2e4a))

## [0.118.1](https://github.com/buchenberg/yaah/compare/v0.118.0...v0.118.1) (2026-10-29)


### Bug Fixes

* **bench:** harden the deterministic mock provider ([36d51ef](https://github.com/buchenberg/yaah/commit/36d51ef462f9ecd78f221f1031e78e16e186c203))
* **bench:** separate mock validation from response building ([fe0a658](https://github.com/buchenberg/yaah/commit/fe0a65890124d1caad6ef3a7b45e1c4da9a9f6c9))

## [0.118.0](https://github.com/buchenberg/yaah/compare/v0.117.1...v0.118.0) (2026-10-29)


### Features

* **proposal:** record review proposal and decision facts ([53407d7](https://github.com/buchenberg/yaah/commit/53407d780dac8d92533abbf153c88a1b4f79dda6))
* **proposal:** record review proposal and decision facts ([e27a157](https://github.com/buchenberg/yaah/commit/e27a1572b80830d5138ee7e575e140349e59fff2))


### Bug Fixes

* **bench:** accept goatherd runtime settlement schemas in verifiers ([af0d6c6](https://github.com/buchenberg/yaah/commit/af0d6c65d9aef15d7d8d2e31d364957a9214078e))
* **bench:** accept goatherd runtime settlement schemas in verifiers ([25d2ee9](https://github.com/buchenberg/yaah/commit/25d2ee966ae574939473a73a9671592272456540))
* **bench:** account OpenCode child tokens and null DB fields ([35a32c0](https://github.com/buchenberg/yaah/commit/35a32c007ff8ffe5176423eca6c16c568aac656a))
* **bench:** count stream child sessions and unknown steps accurately ([40b6347](https://github.com/buchenberg/yaah/commit/40b6347b77e83ecb19415c531c65db9750c76101))
* **bench:** disambiguate recovery sealed-output helper and harden worktree check ([92a1c8f](https://github.com/buchenberg/yaah/commit/92a1c8f8ecb84465ac371b45ecce3c3b388520ab))
* **bench:** harden metrics schema and update pricing ([cf5291b](https://github.com/buchenberg/yaah/commit/cf5291b03fb9e800237473cfbc89b2afbc537c27))
* **bench:** keep child stream totals and distinguish unknown steps ([8a312fe](https://github.com/buchenberg/yaah/commit/8a312fe87e7bf6b66d10d56eb1a0fa8745dc9eb3))
* **bench:** keep DB-path unknown steps consistent with stream fallback ([02d1615](https://github.com/buchenberg/yaah/commit/02d1615fb00a5c28a3ed42fae5acc0a88971e135))
* **bench:** make OpenCode session DB authoritative ([6d5b0bb](https://github.com/buchenberg/yaah/commit/6d5b0bb49638ea6bc3ef7b245bc9efbfb9f7bdb2))
* **bench:** tolerate infinite JSON values and case-insensitive columns ([4918b65](https://github.com/buchenberg/yaah/commit/4918b65a13d974a6e145eef606967469e01ede6d))
* **proposal:** drain the seal-failure decision and bound its reason ([7f321cb](https://github.com/buchenberg/yaah/commit/7f321cb4903f0ebb9b82540bd0d2864fe21e0ddf))
* **proposal:** join the review pair on seal failure and preserve caveats ([797cde3](https://github.com/buchenberg/yaah/commit/797cde3f03040407f0f3db62dedfa1181e68635f))


### Tests

* **proposal:** cover the seal-failure decision under cancellation ([cc9b73f](https://github.com/buchenberg/yaah/commit/cc9b73fda4085d6ad286c7916c9d07aa784f42eb))
* **proposal:** exercise the seal-failure branch end to end ([b7a341d](https://github.com/buchenberg/yaah/commit/b7a341db9cd892ad4136766a5ff76dd7fc77c42d))

## [0.117.1](https://github.com/buchenberg/yaah/compare/v0.117.0...v0.117.1) (2026-10-29)


### Documentation

* **storage:** include refusal and clarify argument caps ([eb6e74a](https://github.com/buchenberg/yaah/commit/eb6e74af53e3069318771937a140b12a1b241809))
* **storage:** record the state.db/trace.db two-tier contract ([1229278](https://github.com/buchenberg/yaah/commit/1229278d87f6459b9f8aa9e76392394aceac99c5))
* **storage:** record the state.db/trace.db two-tier contract ([82bf9a3](https://github.com/buchenberg/yaah/commit/82bf9a3889416bd938386c80fda7654a0a992048))

## [0.117.0](https://github.com/buchenberg/yaah/compare/v0.116.0...v0.117.0) (2026-10-29)


### Features

* **trace:** record session content facts and rebuild transcripts ([1c035c2](https://github.com/buchenberg/yaah/commit/1c035c25095581e6a182909eb54c7ab96ad0d90a))


### Bug Fixes

* **trace:** drop unused tool-name helper (staticcheck U1000) ([9b5b282](https://github.com/buchenberg/yaah/commit/9b5b282fc16683e57460e9ff31bf6eee668df913))
* **trace:** match advertised cwd and runtime containment class ([d90217d](https://github.com/buchenberg/yaah/commit/d90217debfc9f1464f70bc10a0e809471968e4bc))
* **trace:** wire orchestrator store and address review findings ([f705320](https://github.com/buchenberg/yaah/commit/f705320a1b40daa6cb9912497db8015141d83a6b))


### Documentation

* **trace:** put helper comments on the right functions ([3a14ee7](https://github.com/buchenberg/yaah/commit/3a14ee7c86451de1d2a8559989523095f91afc43))

## [0.116.0](https://github.com/buchenberg/yaah/compare/v0.115.0...v0.116.0) (2026-10-29)


### Features

* /fix: prefixes. ([32ccaa2](https://github.com/buchenberg/yaah/commit/32ccaa29883b4839595bf530e23f4ad88a9bfda6))
* ACP model picker via configOptions and session/set_config_option ([#582](https://github.com/buchenberg/yaah/issues/582)) ([d72041e](https://github.com/buchenberg/yaah/commit/d72041ea90fa07b1035b25164545ed25875af507))
* ACP v1 session lifecycle and cross-view session surface ([085b727](https://github.com/buchenberg/yaah/commit/085b727afb850977932160f72986f35147b2f032))
* **acp:** ID-addressed compaction updates (compaction_update + compaction_summary_chunk) ([4d9dd5b](https://github.com/buchenberg/yaah/commit/4d9dd5b94d6179d89c95412a9b98fafb486a1029))
* **acp:** registry readiness — authMethods, session registry, release archives ([#563](https://github.com/buchenberg/yaah/issues/563)) ([701dead](https://github.com/buchenberg/yaah/commit/701deadd7039cacea4da7e2b94b4105d7ca86711))
* **acp:** replace the homemade ACP surface with Agent Client Protocol v1 ([3d81886](https://github.com/buchenberg/yaah/commit/3d81886d0b1089aee2a49650444b3601576256d5))
* **acp:** replace the homemade ACP surface with Agent Client Protocol v1 ([baa86ab](https://github.com/buchenberg/yaah/commit/baa86aba40b41a993ad8ce7749d67dfd3574cab1))
* **acp:** resolve MCP server commands and enforce absolute session cwd ([bee8e7a](https://github.com/buchenberg/yaah/commit/bee8e7a237f8f515fed7778a3a2ce9e80b6a37c6))
* **acp:** session resume/list/close/delete over the shared session store ([8083388](https://github.com/buchenberg/yaah/commit/8083388329dc45b7e4399b72645885329f68afb5))
* **acp:** session_info_update on the session title transition ([ee17f04](https://github.com/buchenberg/yaah/commit/ee17f0409cb15ba6292d5b8b9b44f8e3f4ea6652))
* **acp:** session_info_update on the session title transition ([fbb49ba](https://github.com/buchenberg/yaah/commit/fbb49ba8529b48e6e67ff45bee057d87e5c4afc3))
* **acp:** support session/load so a client can resume a session across processes ([00abacf](https://github.com/buchenberg/yaah/commit/00abacf38a7816e69248317dc889c607090775af))
* **acp:** support session/load so a client can resume across processes ([9306523](https://github.com/buchenberg/yaah/commit/9306523da4f719ce76e6ddfbbf9cbf0193c63e20))
* add evidence guard for stale exploration ([#425](https://github.com/buchenberg/yaah/issues/425)) ([6852c07](https://github.com/buchenberg/yaah/commit/6852c07e1103fe25ca98caaf333a5533f5a2e0ff))
* **agent:** consolidate middleware P0 — cadence-driven nudge (yaah-u4r) ([#547](https://github.com/buchenberg/yaah/issues/547)) ([e63fd7c](https://github.com/buchenberg/yaah/commit/e63fd7c59055c038ee53d534686f12b8ac40018d))
* **agent:** light/deep sleep policy — throttle the deep-sleep fork ([#557](https://github.com/buchenberg/yaah/issues/557)) ([ec7ebeb](https://github.com/buchenberg/yaah/commit/ec7ebebfc6728c971b33ed890dd02b03048e1bd9))
* **bench:** add orchestration Terminal-Bench suite and token splits ([08f5091](https://github.com/buchenberg/yaah/commit/08f5091c63ba644e6bcd4e2d8227c6af26b24841))
* **bench:** add orchestration Terminal-Bench suite and token splits ([aaa8958](https://github.com/buchenberg/yaah/commit/aaa8958f9a19b36fda823c75dbfabef0264619ee))
* **cli:** yaah sessions to list and delete stored conversations ([0734679](https://github.com/buchenberg/yaah/commit/0734679a950a67c1b4d6d31db963acf5cd028b1c))
* **container:** durable proposals, per-role doctor, container pruning ([af7bd47](https://github.com/buchenberg/yaah/commit/af7bd47fabb816a9463e6ea7c23be472ec28665a))
* **container:** durable proposals, per-role doctor, container pruning ([2b36061](https://github.com/buchenberg/yaah/commit/2b36061fb48557dceba66d51011d2c6641db8055))
* **container:** retain proposals in container sessions ([67d94de](https://github.com/buchenberg/yaah/commit/67d94de25e919280669a455b83beb5b2c40335ce))
* **container:** retain proposals in container sessions ([42bf395](https://github.com/buchenberg/yaah/commit/42bf3954179218ea2800dc26568aede8ab31e898))
* **container:** settle container proposals as a GitDelta manifest ([a64a30e](https://github.com/buchenberg/yaah/commit/a64a30ef0bb070b1928e27a255389d96cfc0aa3e))
* **container:** settle proposals as a GitDelta manifest ([58c1410](https://github.com/buchenberg/yaah/commit/58c1410fb8dbe5d8a1336f206f04f47c7007d446))
* **container:** sibling report worlds in container sessions ([2f80b38](https://github.com/buchenberg/yaah/commit/2f80b387d8c7bbe05f4e6b6807b9f4fdf88c0338))
* **container:** sibling report worlds in container sessions ([2341831](https://github.com/buchenberg/yaah/commit/2341831b6f69ca3abfcf343ae1412ca3895f645d))
* decode double-escaped edit arguments and explain snap-confine failures ([5f1a3d2](https://github.com/buchenberg/yaah/commit/5f1a3d236a705fb11971b5a5f34d0d06a6178753))
* decode double-escaped edit arguments and explain snap-confine failures ([1938d2e](https://github.com/buchenberg/yaah/commit/1938d2e38195c991fc794c55e9dfd90914d6c1e0))
* **delegate:** decouple output contract from dispatch substrate ([#476](https://github.com/buchenberg/yaah/issues/476)) ([0429d38](https://github.com/buchenberg/yaah/commit/0429d3816d98b09a4bbba7891948f2e87263be2d))
* **dispatch-world:** report-lane container worlds (yaah-ihfh.3) ([380db3e](https://github.com/buchenberg/yaah/commit/380db3ed5b42dc697a735ec63b0ae3c38161c7c2))
* **grants:** world-relative read/write grants to multi-root confinement (yaah-ihfh.2) ([203decb](https://github.com/buchenberg/yaah/commit/203decb7549e5ac4a2ec0332b42a17e8750ff5b7))
* **jail:** enable macOS Seatbelt containment ([2b3c02e](https://github.com/buchenberg/yaah/commit/2b3c02eceb953c3425ccfb5217459394869d044a))
* **jail:** enable macOS Seatbelt containment ([99efb4a](https://github.com/buchenberg/yaah/commit/99efb4a67113e584850aa408ab9a2cb57f5ed5cf))
* keep a timed-out sub-agent's partial output ([daa856d](https://github.com/buchenberg/yaah/commit/daa856ded8ae22e6e816bb556743efb38cc4f01a))
* keep a timed-out sub-agent's partial output ([3095adc](https://github.com/buchenberg/yaah/commit/3095adc38f76926c2335403dd7c1a6c2e45146e2))
* make shepherd tracing integral ([#390](https://github.com/buchenberg/yaah/issues/390)) ([ec4b639](https://github.com/buchenberg/yaah/commit/ec4b639c2bbb5ccd67a866839d2cd43734d1893b))
* **memory:** hygiene loop — prune dead session + stale compaction atoms ([#553](https://github.com/buchenberg/yaah/issues/553)) ([b9fb77c](https://github.com/buchenberg/yaah/commit/b9fb77c7797b1c629be8026cfaa75b79968b6dc3))
* **memory:** P3 — explicit scope tiers + deep-sleep consolidator dispatch ([#551](https://github.com/buchenberg/yaah/issues/551)) ([954cacf](https://github.com/buchenberg/yaah/commit/954cacf788fe5c5ea7b19e13dd6ed45117d6f216))
* **memory:** P4 introspection — memory/skill stats + learning journey view ([#555](https://github.com/buchenberg/yaah/issues/555)) ([dce8811](https://github.com/buchenberg/yaah/commit/dce88110eb0061eb3a21546b52bcf41ad8b78d0f))
* **memory:** reachable session atoms, promotion, and supersession ([#574](https://github.com/buchenberg/yaah/issues/574)) ([665a5f7](https://github.com/buchenberg/yaah/commit/665a5f7a2d3b74fe6850fda972082727d426dbdc))
* **memory:** session titles, activity timestamps, paged list and delete ([776ac84](https://github.com/buchenberg/yaah/commit/776ac84369ecf124cb9b366fba7c63b8dfad0616))
* print memory entry IDs in the CLI ([281f372](https://github.com/buchenberg/yaah/commit/281f372452ea2cc3206a04ee71494957f9e3d7ad))
* print memory entry IDs in the CLI ([633667c](https://github.com/buchenberg/yaah/commit/633667c8eb6b6b81842ec15a1433d8b63e7788a0))
* report run status instead of a false green in go_test/staticcheck ([7075730](https://github.com/buchenberg/yaah/commit/7075730f30c1825ff1d3feb0e0fcc225151b86c0))
* report run status instead of a false green in go_test/staticcheck ([1795cac](https://github.com/buchenberg/yaah/commit/1795cac7402f191787b70f57e6a03f2c4bdcc6b8))
* **sandbox:** confine retained dispatches on Windows via winacl ([#512](https://github.com/buchenberg/yaah/issues/512)) ([575f5fe](https://github.com/buchenberg/yaah/commit/575f5fecb2d7aa1903109f1535f3bc2ad020ea53))
* **sessions:** interactive --resume picker + web /api/sessions ([263f8f0](https://github.com/buchenberg/yaah/commit/263f8f08bf0b39392d622bc864e94ea5f5eec052))
* **sessions:** interactive --resume picker + web /api/sessions ([47bf4d3](https://github.com/buchenberg/yaah/commit/47bf4d39f8200e20565cfbf43c39082eb95edf87))
* **skill:** lifecycle tracking — provenance, usage, archive-not-delete, ledger (P1) ([#549](https://github.com/buchenberg/yaah/issues/549)) ([bd6968f](https://github.com/buchenberg/yaah/commit/bd6968fe026461f4902682d1c152b5a385775c37))
* **skill:** P2 guardrails — schema validation, description limits, security scan, recursion guard ([#550](https://github.com/buchenberg/yaah/issues/550)) ([44ac809](https://github.com/buchenberg/yaah/commit/44ac809ad33651f5dde4171bd14328a9b719f9b4))
* **subagent:** dispatch worlds, world-relative grants, and the Shepherd parity ledger ([59373a2](https://github.com/buchenberg/yaah/commit/59373a2ab778d314bc96abaab05ffe9a68fd1758))
* **subagent:** dispatch-world ladder + parity ledger (yaah-ihfh) ([cd4b32c](https://github.com/buchenberg/yaah/commit/cd4b32cb8c4ffbf579dd3d4d5348ad5fe0533b33))
* surface sub-agent dispatch identity in prompts and errors ([b49f5a0](https://github.com/buchenberg/yaah/commit/b49f5a0f30db69e3d62d9e0dae73dd2a46af1038))
* **tools:** a tool belt the registry enforces at registration ([#504](https://github.com/buchenberg/yaah/issues/504)) ([8ab48b2](https://github.com/buchenberg/yaah/commit/8ab48b247d4ca383d331aa39a030b2a4b62e7edc))
* **tui:** bump tviewmd to v0.3.1 ([#408](https://github.com/buchenberg/yaah/issues/408)) ([97019b4](https://github.com/buchenberg/yaah/commit/97019b4b37db971e2faa3e76a6fa86ea431bc81f))
* **tui:** show subagents only in the dedicated pane ([#401](https://github.com/buchenberg/yaah/issues/401)) ([893335d](https://github.com/buchenberg/yaah/commit/893335de43f42ac8acca639ffdb2bd61cc194313))
* **tui:** single-rune wide emoji for tool icons ([#397](https://github.com/buchenberg/yaah/issues/397)) ([a57f3eb](https://github.com/buchenberg/yaah/commit/a57f3eb06464e1522fc73d7e02ba5a0fc1bad3e9))
* **ui:** surface workspace and dispatch world in every UI ([5feda39](https://github.com/buchenberg/yaah/commit/5feda397f6e6c8072334f504c7528a28a692fe6f))
* **ui:** surface workspace and dispatch world in every UI ([ca3b3f1](https://github.com/buchenberg/yaah/commit/ca3b3f1cf68a10e68fd204e824943c68595ae8b5))
* **workspace:** record accepted container changes as typed trace effects ([b93975c](https://github.com/buchenberg/yaah/commit/b93975cb2d4675f0e46445726bdbc1cfc3b8a0f1))
* **workspace:** record accepted container changes as typed trace effects ([5515fa4](https://github.com/buchenberg/yaah/commit/5515fa49b4881d95ca5d58b887ac64a43ea0fd3e))
* **workspace:** route the container lane through the goatherd sandbox seam ([3e9a7e9](https://github.com/buchenberg/yaah/commit/3e9a7e9a71ff376d8296b19bde1a0fc545078202))
* **workspace:** route the container lane through the goatherd sandbox seam ([afcbc94](https://github.com/buchenberg/yaah/commit/afcbc94eb2d96e0a09458e942d2d3152c481984d))


### Bug Fixes

* **acp:** advertise the model picker on session/new and session/load ([#586](https://github.com/buchenberg/yaah/issues/586)) ([db160be](https://github.com/buchenberg/yaah/commit/db160be292774f580227e1ce1b2d05acd52a80fc))
* **acp:** apply bot review findings ([0b6e236](https://github.com/buchenberg/yaah/commit/0b6e236b19ef46157e5f69f41498ae63b9cb4d88))
* **acp:** bound the shutdown join and clarify truncate docs ([38de6f1](https://github.com/buchenberg/yaah/commit/38de6f132f9663605f745c965bfe8290ebc5d24c))
* **acp:** report turn-budget stops and explain stripped tools ([#584](https://github.com/buchenberg/yaah/issues/584)) ([bb4213f](https://github.com/buchenberg/yaah/commit/bb4213f2dfb1f53e7aa9b81d9fadacc67cd2e591))
* **acp:** review-round fixes for session_info_update ([eb4ed35](https://github.com/buchenberg/yaah/commit/eb4ed35e479eed5fada2d15d8f1e659a0d4d6f86))
* **acp:** second review round - background markers, close outside lock, guarded reads ([ea7a7e8](https://github.com/buchenberg/yaah/commit/ea7a7e823351bc020ef66f5a5d1dfb31aade5d33))
* **acp:** shared canonical filter, unwired-delete ordering, portable tests ([e4407a0](https://github.com/buchenberg/yaah/commit/e4407a0cf5782883d6cbebcad22ddf499cba34a7))
* **acp:** skip internal user-role rows on replay; guard History writers; doc fixes ([2773488](https://github.com/buchenberg/yaah/commit/2773488f00cc08298a1d620aadde76b04d4cbfa1))
* **acp:** tolerate clients that omit clientInfo in initialize ([5e7d092](https://github.com/buchenberg/yaah/commit/5e7d092b34f59e72fdf73daa07590778056d602b))
* address review findings on memory drain and ACP multi-session ([3d56b28](https://github.com/buchenberg/yaah/commit/3d56b28add6744c177e64db79b4cf98bad42e515))
* an unset network policy is the config default, not a refusal ([2acaa76](https://github.com/buchenberg/yaah/commit/2acaa76fa9cf220590bc3118d41711675fa8ddcc))
* attribute run timeouts and let compaction use the provider cap ([911e6b6](https://github.com/buchenberg/yaah/commit/911e6b685dc5616e90b29636382878b6076a4c3b))
* attribute timeouts to the dispatch budget ([ebda825](https://github.com/buchenberg/yaah/commit/ebda8254583d3ee484ea2b94bf10187b1fbf37c3))
* **bench:** address PR review on orchestration verifiers and usage accounting ([13b634c](https://github.com/buchenberg/yaah/commit/13b634c6f906aef60a11a466cbc974f9802007a9))
* **bench:** close remaining review nits ([93bd230](https://github.com/buchenberg/yaah/commit/93bd230a82ac48e3d5f0ce02a1730e4d1c9f7668))
* **bench:** require enforced confinement in orch-confinement ([5d0b51c](https://github.com/buchenberg/yaah/commit/5d0b51ce38f211628978604f5a8c1d6b64c21283))
* **calculate:** reject non-finite and out-of-range int64 operands ([#433](https://github.com/buchenberg/yaah/issues/433)) ([468faab](https://github.com/buchenberg/yaah/commit/468faab300ca1d5ccb6f9bfe82258babd051ffe0))
* **calculate:** validate the shift count conversion too ([#435](https://github.com/buchenberg/yaah/issues/435)) ([4a41c6a](https://github.com/buchenberg/yaah/commit/4a41c6a429f6f4594f3dbcdbfcb7e5bac389cf67))
* **cli:** join memory args, document '--' boundaries, scope agent flags, unify serve ([#587](https://github.com/buchenberg/yaah/issues/587)) ([e8d57d2](https://github.com/buchenberg/yaah/commit/e8d57d2981f8c28ec32c94402925811f9a97e711))
* **consolidate:** dedupe atoms against existing memory before writing ([#559](https://github.com/buchenberg/yaah/issues/559)) ([03258a9](https://github.com/buchenberg/yaah/commit/03258a9824923ead1a08ede178d095ea5a96baac))
* **container-settlement:** basis-aware apply + doc accuracy ([9713706](https://github.com/buchenberg/yaah/commit/9713706198634443fce54fcec4e1055583d1f925))
* **container:** address review — pausing is live, role lanes, rehydrate warnings ([775fb31](https://github.com/buchenberg/yaah/commit/775fb3142b084b400b7f9cb2df374de461b34fd7))
* **container:** bound the serialized capture release ([e9700de](https://github.com/buchenberg/yaah/commit/e9700deb8bd36d93b16a5cc67d11fbab6b44a145))
* **container:** make container-session sibling worlds reachable ([b91d39d](https://github.com/buchenberg/yaah/commit/b91d39d34f812c19fd19a6a57db82432315b350b))
* **container:** only degrade unavailable worlds; restore dispatch docs ([b587af6](https://github.com/buchenberg/yaah/commit/b587af687c58c4a958ac287cb00ee7de9a1fe0e1))
* **container:** policy fallback, synchronized capture, lane docs ([a4cbabb](https://github.com/buchenberg/yaah/commit/a4cbabba4a49c5ac87c2b156ed49ed631db66511))
* **container:** probe capture releasability before capturing ([ea603b6](https://github.com/buchenberg/yaah/commit/ea603b6851e513c70115c0e59a1737e4b471a060))
* **container:** require a releasable capture for isolated session backends ([848acdf](https://github.com/buchenberg/yaah/commit/848acdf14deef34245da9379856886c27faa7441))
* **container:** serialize capture release and join create failures ([f0b86f0](https://github.com/buchenberg/yaah/commit/f0b86f0eef84c4bc45fa2ef3fa5702c67d2b522e))
* **container:** session select releases capture; avoid chmod; worldinfo ([3b057c6](https://github.com/buchenberg/yaah/commit/3b057c6dd435ed1319e8bcebeb633ce3ed3b09f6))
* default the OTLP endpoint to the HTTP port ([ec56785](https://github.com/buchenberg/yaah/commit/ec56785e0b1da0710f52506debd54abf0eee8e5c))
* **dispatch-world:** gate proposal containers and refuse restrictive egress ([72f595d](https://github.com/buchenberg/yaah/commit/72f595d8a2162c668ba0f87ff9700921dc227b6c))
* **dispatch-world:** platform-honest egress test; tidy git_delta comments ([832641a](https://github.com/buchenberg/yaah/commit/832641a9d1a11b1fef06a3dd1d873d3a18a67ab0))
* **dispatch-world:** review fixes — grants honesty, hint path, doctor ([51875a0](https://github.com/buchenberg/yaah/commit/51875a07d92621df8740cb93c7482accb6df739f))
* display cache-inclusive context usage for Anthropic-shaped providers ([#419](https://github.com/buchenberg/yaah/issues/419)) ([842ee62](https://github.com/buchenberg/yaah/commit/842ee622ca29a96c5236bd0de8fc45c2a2532f7c))
* **doctor:** load the role registry before per-role world checks ([f0538c6](https://github.com/buchenberg/yaah/commit/f0538c609cf6244989d07be1df3cfdbc9e396659))
* **doctor:** resolve proposal overrides in container sessions; guard session release ([56b8b05](https://github.com/buchenberg/yaah/commit/56b8b05ab6fc5df8e1705be38894f9aed2e4aa0f))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([5f89845](https://github.com/buchenberg/yaah/commit/5f89845429134c9d0b11fab7b91317da116634ee))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([85a3ef9](https://github.com/buchenberg/yaah/commit/85a3ef97fb358a787d75a0c370ebd083b138f115))
* **git-delta:** review fixes — backend precondition, Paths contract ([14620dc](https://github.com/buchenberg/yaah/commit/14620dc0e89cf3a2dff7bf52859b374a451e1afd))
* **git-delta:** Windows — fsync needs a writable handle; modes are a no-op ([618a3b2](https://github.com/buchenberg/yaah/commit/618a3b276d8c157fe66c178a83e497a64d6f533b))
* **grants:** review fixes — all-readonly means nothing writable ([dae97bb](https://github.com/buchenberg/yaah/commit/dae97bbd86d78ab0e34dfd1194d92948ceb7a74a))
* guard process status reads with a mutex ([#421](https://github.com/buchenberg/yaah/issues/421)) ([ef4703d](https://github.com/buchenberg/yaah/commit/ef4703d0d0418f6dd88def00678c758b8effd4a5))
* **llm,prompts:** recover attribute-style tool-call dialects, guard markup-only reports, gate prompts on real tool sets ([23db4c8](https://github.com/buchenberg/yaah/commit/23db4c8947012f924894a2d907915679e0f28517))
* **llm,runner:** harden dialect recovery per [#333](https://github.com/buchenberg/yaah/issues/333) review ([64c4f1d](https://github.com/buchenberg/yaah/commit/64c4f1ddfc9e93a0df3e1dd5776d97d668fec79d))
* **llm:** a closed errs must not discard a buffered finish chunk ([71f69a7](https://github.com/buchenberg/yaah/commit/71f69a77772a32e4494557f7e49cb31095a4f901))
* **llm:** a closed errs must not discard a buffered finish chunk ([40be73f](https://github.com/buchenberg/yaah/commit/40be73f3262cdb06689b9a17ffde486d590d9a64))
* **llm:** accept all DSML attribute spellings and flush held tails ([#578](https://github.com/buchenberg/yaah/issues/578)) ([8c28569](https://github.com/buchenberg/yaah/commit/8c28569fc4f9b4d035a4cf1593636731d7e69cea))
* **llm:** recover attribute-style tool-call dialect; flag markup-only sub-agent reports ([c5d5d59](https://github.com/buchenberg/yaah/commit/c5d5d59e27926f645175ed0df3cb9c4dffcd3878)), closes [#314](https://github.com/buchenberg/yaah/issues/314)
* **llm:** recover variant DSML tool calls and reject unparsable blocks ([#576](https://github.com/buchenberg/yaah/issues/576)) ([d530568](https://github.com/buchenberg/yaah/commit/d5305681183c278606383bd6cd0da2149ea39788))
* **llm:** retry output-budget exhaustion with a doubled cap ([#400](https://github.com/buchenberg/yaah/issues/400)) ([9eeab58](https://github.com/buchenberg/yaah/commit/9eeab58b12cbf78ad1d5f8e06808ee266f9c7da5))
* make context compaction fire and persist in one-shot runs ([#428](https://github.com/buchenberg/yaah/issues/428)) ([71717ef](https://github.com/buchenberg/yaah/commit/71717ef09357f71618ca80e0b2e0832da63409d4))
* make the Phase 3 tests OS-portable ([ba7da8f](https://github.com/buchenberg/yaah/commit/ba7da8fd4b5d380c9baf4c43e34d62edf90f0cf4))
* **memory:** drain in-flight embedding writes before closing DB ([ca19d18](https://github.com/buchenberg/yaah/commit/ca19d186bd5d8a924005acc8e349b1c5d6f35133))
* **memory:** stamp the floor version outside the repair transaction ([cee06c9](https://github.com/buchenberg/yaah/commit/cee06c91417f18e7ad6af3d8b1264edc446ba8d3))
* **memory:** transactional delete, one-shot backfill, NULL-tolerant legacy reads ([f554926](https://github.com/buchenberg/yaah/commit/f554926913fb4386b26a3de21711f9e7dbc69968))
* **memory:** version-gated self-healing backfill ([c56eb23](https://github.com/buchenberg/yaah/commit/c56eb235db722828c5272f63b0bdb1b2c6a832b4))
* mint unique process ids under concurrent starts ([#422](https://github.com/buchenberg/yaah/issues/422)) ([217f656](https://github.com/buchenberg/yaah/commit/217f6568e754e6513494d9195394f213236944e7))
* **plans:** create exclusively and replace atomically ([#568](https://github.com/buchenberg/yaah/issues/568)) ([1495402](https://github.com/buchenberg/yaah/commit/14954029b2f29e661ff40af38e30d9c0378e1a99))
* **plans:** stop Edit from deleting unmodelled frontmatter ([#570](https://github.com/buchenberg/yaah/issues/570)) ([2989065](https://github.com/buchenberg/yaah/commit/29890654b7f61b72a7901b6beeec7b3603088df1))
* preserve unknown role frontmatter keys on edit ([#423](https://github.com/buchenberg/yaah/issues/423)) ([a3bc524](https://github.com/buchenberg/yaah/commit/a3bc52459ccfa83e6a8a2ca5e4a16e76917deb53))
* **prompts,runner:** gate shell imperative and tool guidance on the role's tool set; raise goat role timeout ([4c32baa](https://github.com/buchenberg/yaah/commit/4c32baa3341d2ebdebb8c156310f35d6e359b98e)), closes [#329](https://github.com/buchenberg/yaah/issues/329) [#319](https://github.com/buchenberg/yaah/issues/319)
* **providers:** accept signature-only 400s as replay rejections ([1d07fd3](https://github.com/buchenberg/yaah/commit/1d07fd39731cf7e26958f9ec4dfe2f4c40ed72f6))
* **providers:** fall back when an endpoint rejects unsigned thinking ([f350e2d](https://github.com/buchenberg/yaah/commit/f350e2dc06fc509903e877b4adc8e862c7a2d8c3))
* **providers:** make thinking mode config-authoritative and stop stripping it ([#392](https://github.com/buchenberg/yaah/issues/392)) ([46b350f](https://github.com/buchenberg/yaah/commit/46b350f5a9430f6796d0f8b9189870d36875f5c8))
* **providers:** only downgrade replay when the retry proves the rejection ([483fb13](https://github.com/buchenberg/yaah/commit/483fb13b94448376b611a7a5460188c607daac01))
* **providers:** replay unsigned thinking as a thinking block, not text ([c82c3d2](https://github.com/buchenberg/yaah/commit/c82c3d20c5adf2638ff898d3451742eccb6c3ac5))
* **providers:** replay unsigned thinking as a thinking block, not text ([301997f](https://github.com/buchenberg/yaah/commit/301997f5f205ae9f81eb1652e21f6a4c6d9dadbd))
* **providers:** require invalid_request_error for signature-only fallbacks ([adfb819](https://github.com/buchenberg/yaah/commit/adfb8197514917c6b00908486977e1ead455e80e))
* **providers:** stop sending cache_control to providers that reject it ([5a44d54](https://github.com/buchenberg/yaah/commit/5a44d54349bd526742293d0dbc91322f423af583))
* **providers:** stop sending cache_control to providers that reject it ([5b96626](https://github.com/buchenberg/yaah/commit/5b96626f6d98b63eecbb47ca79ed60b410c0054f))
* **providers:** tighten the replay-rejection match to replayed thinking ([d4fc745](https://github.com/buchenberg/yaah/commit/d4fc745da1c09c167de0d95026d41f6f429b484a))
* **providers:** treat code-less signature 400s as replay rejections ([7f0841f](https://github.com/buchenberg/yaah/commit/7f0841fe7389a9dc4c336bbcb198cb2304313b99))
* raise the output-token budget and attribute provider failures ([f8c3c51](https://github.com/buchenberg/yaah/commit/f8c3c51325886211e8f3c82eb6ad56bcdc3545e9))
* raise the output-token budget and classify exhaustion ([24ba883](https://github.com/buchenberg/yaah/commit/24ba8835f0d3ba5778e85869f090c8f59a11b68d))
* reject path traversal in plan names ([#420](https://github.com/buchenberg/yaah/issues/420)) ([e241d87](https://github.com/buchenberg/yaah/commit/e241d876d24210b65f1c1c39f0a1ccb344223b47))
* **runner:** the isolated lane's Go check uses the project root ([#511](https://github.com/buchenberg/yaah/issues/511)) ([d01bf27](https://github.com/buchenberg/yaah/commit/d01bf277f32836c785c4c746c54243205002df68))
* **session:** read messages/msgIdx under RLock in loopBuilder ([9dceb7d](https://github.com/buchenberg/yaah/commit/9dceb7dac7500c709f64412155d6a8e8a80caa99))
* **sessions:** normalize the legacy --resume &lt;id&gt; form on every surface ([24b88c3](https://github.com/buchenberg/yaah/commit/24b88c334e74d909b42779046dfb02d037dc9e3a))
* **sessions:** normalize the legacy --resume &lt;id&gt; form on every surface ([3e1f84d](https://github.com/buchenberg/yaah/commit/3e1f84d2bc97aec04cf089994b39ca18fe12ecce))
* **sessions:** review round + Windows CI for the resume picker and /api/sessions ([c31154b](https://github.com/buchenberg/yaah/commit/c31154b7f37b32639fe80f1ba3c74034f753315d))
* **sessions:** review round on the resume argv splice ([652040f](https://github.com/buchenberg/yaah/commit/652040ffa9e337e3a08f43b4629fed6eb617144e))
* **staticcheck:** say when the analyzer is too old for the toolchain ([#571](https://github.com/buchenberg/yaah/issues/571)) ([547061b](https://github.com/buchenberg/yaah/commit/547061be0280a5eef6d5139e33cf0f3885b54206))
* strip quotes from plan frontmatter values ([c10b686](https://github.com/buchenberg/yaah/commit/c10b68666ed0ed7be0f9d6c3ef35e259b5362583))
* **supervision:** stop warning on first-time file writes ([#436](https://github.com/buchenberg/yaah/issues/436)) ([0b0db3d](https://github.com/buchenberg/yaah/commit/0b0db3dab475c9621ed6fa9187a279c456a07366))
* **tests:** assert the shim against the escaper, and make escaping byte-wise ([2e4857d](https://github.com/buchenberg/yaah/commit/2e4857df2ff972a60496732d2889c0d674e101b1))
* **tests:** resolve the temp workdir the way the validator does ([5906f96](https://github.com/buchenberg/yaah/commit/5906f9646505de678ac57821ae5924869c01c0da))
* **tools:** address retrieval review — floor backstop, honest labels ([e58a9ae](https://github.com/buchenberg/yaah/commit/e58a9aeaae83cf7b7ee73fd493c98a23f78fdd3f))
* **tools:** address review — export before Settle, sanitize id, wire Outcome ([b5f5e1e](https://github.com/buchenberg/yaah/commit/b5f5e1e148c42c03bac53b99e699a272feca5057))
* **tools:** keep the belt notice name-free and stop the typo check false-flagging ([#506](https://github.com/buchenberg/yaah/issues/506)) ([ff4ced8](https://github.com/buchenberg/yaah/commit/ff4ced8b48bb5f6acfb493559c804e3f0edf955e))
* **tools:** label memory_search retrieval path and surface vector errors (yaah-17s) ([c4d3597](https://github.com/buchenberg/yaah/commit/c4d3597e309885a3c7d02af42fa3c9933a6e91f0))
* **tools:** memory/skill retrieval honesty — label the path, surface degradation ([4b63abd](https://github.com/buchenberg/yaah/commit/4b63abdd7c1e6bf821fe8e0e208fdaf2e3bc1c64))
* **tools:** psExecutable returns "" when no PowerShell is installed ([#387](https://github.com/buchenberg/yaah/issues/387)) ([9960736](https://github.com/buchenberg/yaah/commit/9960736026353e12e636d5405ea421e58504f484))
* **tools:** second review round — union literal matches, share labels ([8d592d0](https://github.com/buchenberg/yaah/commit/8d592d06211042c984cafe1814b89979ad48b3be))
* **tools:** session-scoped proposal registry, honest teardown/wait/cancel reporting ([79f7a84](https://github.com/buchenberg/yaah/commit/79f7a8436710e867c6cf557794b56712ed49519a))
* **tools:** session-scoped proposal registry, honest teardown/wait/cancel reporting ([fa38f6b](https://github.com/buchenberg/yaah/commit/fa38f6b591c438243df4bb3b6c3b76f04ff5e635))
* **tools:** skill search relevance floor and surfaced embed errors (yaah-92p) ([59e8e19](https://github.com/buchenberg/yaah/commit/59e8e19e6a8aff2407d50eb93a56f5d0d49f309c))
* **tools:** stop treating --abbrev as a value flag for branch ([ce83abe](https://github.com/buchenberg/yaah/commit/ce83abe37ee1858f48781fd94f8aea0e6dd47dea))
* **tools:** third review round — separate keyword scale, share path labels ([e300873](https://github.com/buchenberg/yaah/commit/e3008733595ca0aa382bb28bc2c12771d841efcf))
* **tools:** typed Outcome for settle verbs — release honesty ([96ce841](https://github.com/buchenberg/yaah/commit/96ce841d41708e77f1ae720d47e7ad1fba03e328))
* **tools:** typed Outcome for settle verbs — release honesty ([0d36c78](https://github.com/buchenberg/yaah/commit/0d36c786f2ca03d19edadd9ab161eb2a4ba3f024))
* **tui:** bump tviewmd to v0.3.0 ([#404](https://github.com/buchenberg/yaah/issues/404)) ([86f0703](https://github.com/buchenberg/yaah/commit/86f07034e0a610654a27ded7dea60a318533da82))
* **tui:** complete colon commands, add typeahead, stop from any focus ([73b67dd](https://github.com/buchenberg/yaah/commit/73b67ddcb62c669e4a26a7e861696c730a53da38))
* **tui:** make between-run subagent delivery view-safe ([#403](https://github.com/buchenberg/yaah/issues/403)) ([0bc68c8](https://github.com/buchenberg/yaah/commit/0bc68c822296a06530e8d3f062edb9b2af2c1485))
* **tui:** mirror the prompt_caching knob in the pane; correct the sub-agent doc list ([35b1731](https://github.com/buchenberg/yaah/commit/35b173160becd233b5aac014d56a46f738055a4c))
* **tui:** show the resolved middleware pipeline in the info pane ([f466a3f](https://github.com/buchenberg/yaah/commit/f466a3f4f3c4c3c53667e42c762bb6ad96e22983))
* **tui:** show the resolved middleware pipeline in the info pane ([e62bddd](https://github.com/buchenberg/yaah/commit/e62bddd30f9418257edbe548f6d936f952d55481))
* **ui:** address PR review — background world seeding, report-lane fidelity ([82fea96](https://github.com/buchenberg/yaah/commit/82fea969ad1a942d5a2e0d0b314e061097f9f883))
* **web:** accessibility, security headers, theming, and dead client paths ([#567](https://github.com/buchenberg/yaah/issues/567)) ([208beca](https://github.com/buchenberg/yaah/commit/208becadebbe08d98fabf9a27c211c6d296075f3))
* **web:** improve accessibility, markdown spacing, and theme consistency ([#407](https://github.com/buchenberg/yaah/issues/407)) ([41e881d](https://github.com/buchenberg/yaah/commit/41e881d6e0740586a3a173c63e2ef4a3bf9a2b65))
* **web:** keep the dispatch world on the start frame only ([42873d2](https://github.com/buchenberg/yaah/commit/42873d2b739bb03c0f1b6af25a6e9f7887eb145a))
* **web:** repair the wedged-input state machine (P1 cluster) ([#565](https://github.com/buchenberg/yaah/issues/565)) ([7d0b358](https://github.com/buchenberg/yaah/commit/7d0b35878a6e0a892460c13d3e21529b6ee66d0b))
* **workspace:** make the config-passthrough test platform-independent ([79904da](https://github.com/buchenberg/yaah/commit/79904dabc1681d11ea680f52f8516e637ecf873c))
* **workspace:** mode changes made in a container session survive accept ([e998e9b](https://github.com/buchenberg/yaah/commit/e998e9b39e56ce6a18a9d9e2b193f97f00d97515))
* **workspace:** never impose a guessed mode on the host during apply-out ([9782c0d](https://github.com/buchenberg/yaah/commit/9782c0d46d97c7e31b2ecc52a64009f162460f7c))
* **workspace:** review fixes — consume the approval, lock the sink, sharpen two tests ([670a418](https://github.com/buchenberg/yaah/commit/670a4185db8b873ddf02ba04092d7776a4a267ae))
* **workspace:** review fixes — say "unknown" not "0", and make the sink lock real ([6b6725a](https://github.com/buchenberg/yaah/commit/6b6725a3e5ec2278de0dc9c906f98646c92073b4))


### Performance Improvements

* **prompts:** drop the tool quick-reference card from the system prompt ([#501](https://github.com/buchenberg/yaah/issues/501)) ([1fde0dc](https://github.com/buchenberg/yaah/commit/1fde0dcca9978d445c1cbe9d2cc12131b90a9f68))
* **roles:** trim the built-in sub-agent tool belts and gate them on the environment ([#509](https://github.com/buchenberg/yaah/issues/509)) ([3c3142a](https://github.com/buchenberg/yaah/commit/3c3142a4f351949d7d633d95575c0fa8f2729974))
* **runner:** byte-stable sub-agent prompt prefix for fan-out caching ([#499](https://github.com/buchenberg/yaah/issues/499)) ([5d927a7](https://github.com/buchenberg/yaah/commit/5d927a7715d8b8f07aae18dba2bfa193940b5abb))


### Code Refactoring

* **bench:** improve orchestration verifier security and accuracy ([6f601bb](https://github.com/buchenberg/yaah/commit/6f601bb92450cf9d8f0c8330a39e01441ab430b1))
* **memory:** ErrMemoryNotFound sentinel for not-found deletes/updates ([317a109](https://github.com/buchenberg/yaah/commit/317a109e0721cc133c4fb7ca73d681cf425ea57e))
* **memory:** ErrMemoryNotFound sentinel for not-found deletes/updates ([7e3cca9](https://github.com/buchenberg/yaah/commit/7e3cca933611d1ab0190c235779b8b821f5a57da)), closes [#328](https://github.com/buchenberg/yaah/issues/328)


### Documentation

* **acp:** session lifecycle surface (resume/list/close/delete) ([d5d143e](https://github.com/buchenberg/yaah/commit/d5d143e0f5be9067f6848bea630f1238caae9241))
* address review feedback on plans and runbooks ([f1c283f](https://github.com/buchenberg/yaah/commit/f1c283f9dc0924186fca2167a1e2e886e2579ab2))
* address the second review pass ([88be933](https://github.com/buchenberg/yaah/commit/88be933ada4250c31fa4b1811a856f1558656670))
* **agent:** compaction-as-sleep design note (yaah-u4r) ([#546](https://github.com/buchenberg/yaah/issues/546)) ([6ee7333](https://github.com/buchenberg/yaah/commit/6ee7333edb018c679c8e1ec20509bdcd4fb140a5))
* **bench:** record Hermes coding-suite comparison ([592f802](https://github.com/buchenberg/yaah/commit/592f802d2008b2e18fee49309587795590ab0ee9))
* **bench:** record Hermes coding-suite comparison ([88485d6](https://github.com/buchenberg/yaah/commit/88485d678c8aa708d23ccc40645c912175f1cab4))
* **bench:** record the 2026-10-20 full coding-suite run ([#494](https://github.com/buchenberg/yaah/issues/494)) ([d40b0bd](https://github.com/buchenberg/yaah/commit/d40b0bd993ce841539068b305cf61d20b938f0d9))
* **bench:** record the first full minimal-suite run ([#493](https://github.com/buchenberg/yaah/issues/493)) ([c100519](https://github.com/buchenberg/yaah/commit/c100519c8abf1fd593a9bc9aee75426a5394c7bf))
* correct stale commands, defaults, and behavior claims ([6910359](https://github.com/buchenberg/yaah/commit/69103591429db4214335511a4e6661c35a60d521))
* correct who reviews sealed proposal diffs ([ef8ce9f](https://github.com/buchenberg/yaah/commit/ef8ce9fa04279b45414d56f195a3138e3ea9e4cd))
* drop the dangling clause in readPickerLine's contract ([49607f5](https://github.com/buchenberg/yaah/commit/49607f5cf21f577007b07d1075eec779c3795c81))
* finish the wiring-chain rename in architecture.md ([3592a75](https://github.com/buchenberg/yaah/commit/3592a75d1fbe51ae2779e37631c6d95e8c7546dd))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([72c2486](https://github.com/buchenberg/yaah/commit/72c2486aed7d6fad084ea3cef6bbce5ec5ca1dec))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([2120b08](https://github.com/buchenberg/yaah/commit/2120b0806e8140836fc2a63bccb7a6b5c1397115))
* **llm:** note the end-of-stream contract on the closed-errs path ([1e4314b](https://github.com/buchenberg/yaah/commit/1e4314bf45f3940266983ee439e24cafa0fb13c5))
* **parity:** GitDelta design and D11 for container settlement ([a881f04](https://github.com/buchenberg/yaah/commit/a881f042acda32f194c52a42d443a9e233911ac5))
* **parity:** pins for croft-dlb; the blocker is settlement wiring ([97282e5](https://github.com/buchenberg/yaah/commit/97282e55008a7aefbf74ce1a8fe1e619d910ae28))
* point the dynamic delegate schema at delegate_schema.go ([60da262](https://github.com/buchenberg/yaah/commit/60da262b5fcfd645e9eaf6ba8787becd4c9d90b5))
* point the dynamic delegate schema at delegate_schema.go ([2feb13a](https://github.com/buchenberg/yaah/commit/2feb13a71f18bdd468c5f018aee4eecde45fd0ef))
* prepare documentation for 1.0 ([8f7ac3c](https://github.com/buchenberg/yaah/commit/8f7ac3c93006b1f237c74eaad7540485154fd078))
* **prompts:** state that shell commands already start in the cwd ([#430](https://github.com/buchenberg/yaah/issues/430)) ([9acd085](https://github.com/buchenberg/yaah/commit/9acd085703ade2f50d2ce615d7067fad3da0336b))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([9ab910f](https://github.com/buchenberg/yaah/commit/9ab910f6715ec0ed800f6475b3d1e23ca67fae13))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([95a4fcb](https://github.com/buchenberg/yaah/commit/95a4fcb35b63a02e8b7a5ecfae9675487fdf3275))
* remove completed plans and historical records ([a4b705e](https://github.com/buchenberg/yaah/commit/a4b705e2d54af4425db8710b73fe32976e692d71))
* rewrite README and audit reference docs for 1.0 ([af54589](https://github.com/buchenberg/yaah/commit/af54589d156f68e4624a2c1689ce8cc34ecfe5d5))
* rewrite README memory section — honest optimization framing ([#561](https://github.com/buchenberg/yaah/issues/561)) ([8143e1a](https://github.com/buchenberg/yaah/commit/8143e1aece88dc40d7accd3766b64a75f039670e))
* speculation is next, not in progress ([027758a](https://github.com/buchenberg/yaah/commit/027758a8ea776b926be1fcfbaa8b4fe9b71066de))
* speculation is the next item, not in progress ([cb808e2](https://github.com/buchenberg/yaah/commit/cb808e2a2ad2782e8b4753b9a68ad278b86dc3e1))
* **test:** review fixes — WithWritableRoots semantics, assert refusal ([c438050](https://github.com/buchenberg/yaah/commit/c4380505f37d83204fd646f40f476d6e3186b42c))
* **tools:** memory_search tag forces keyword-only recall (yaah-h4e) ([e2a8481](https://github.com/buchenberg/yaah/commit/e2a8481130fe875d864cbe978c60e25f8961d9aa))
* update README formatting and orchestration descriptions ([2797796](https://github.com/buchenberg/yaah/commit/2797796447761deae935401c7216e706c7a6a8f4))


### CI / Build

* **release:** recover release assets after a failed release run ([#580](https://github.com/buchenberg/yaah/issues/580)) ([c5e84fa](https://github.com/buchenberg/yaah/commit/c5e84fa8e21a9ef59977ba6cebbe8db75bfc236b))


### Tests

* **bench:** fix orchestration task defects and record full-suite results ([ba41357](https://github.com/buchenberg/yaah/commit/ba41357f91e86ee904c7377c21989f4242b136a5))
* **container:** assert dispatch teardown in the live lane ([e5e01a8](https://github.com/buchenberg/yaah/commit/e5e01a8eff740d24ef9bab2cf69aec24afbe8a6e))
* **container:** drop the unreachable warning assertion ([f437e8f](https://github.com/buchenberg/yaah/commit/f437e8f46dbd9df1f5707d7011f6791b6595ce17))
* **container:** live dispatch-container proposal lane ([f950681](https://github.com/buchenberg/yaah/commit/f950681089f71befec8914c8b4fc21a0101785ea))
* **container:** live dispatch-container proposal lane ([ad1c2f7](https://github.com/buchenberg/yaah/commit/ad1c2f78a8034ddfc99c3f37ac7d6b83a9b7f378))
* **git-delta:** skip Unix mode assertions on Windows ([9079f16](https://github.com/buchenberg/yaah/commit/9079f169b9c2c9c2c61f076a36f7ccc213c8b6ba))
* **memory:** assert UpdateMemory not-found wraps ErrMemoryNotFound ([052aa44](https://github.com/buchenberg/yaah/commit/052aa44388948d8c4f765261091f23917c3d56ce))
* name the dispatch accounting test for what it now asserts ([9170a25](https://github.com/buchenberg/yaah/commit/9170a25c0125240d09524fea411ff96af1edd977))
* **parity:** pin landlock and winacl versions too ([ae62f9d](https://github.com/buchenberg/yaah/commit/ae62f9df57efef9734eec2dc210e2b7739cd3b8d))
* **tools:** give each speculation attempt distinct content ([#395](https://github.com/buchenberg/yaah/issues/395)) ([12219a1](https://github.com/buchenberg/yaah/commit/12219a1c862bda91e7f630f0cafbbd7c9111c7e2))
* **workspace:** actually pin the modeFromSandbox gate ([9587152](https://github.com/buchenberg/yaah/commit/958715246ae035e4c42a610105e1d682d0576cf1))
* **workspace:** read the symlink mode instead of assuming Linux's 0777 ([c6c477b](https://github.com/buchenberg/yaah/commit/c6c477bc539806c32fa483a0d1a825fa7a4ff630))
* **workspace:** skip the mode-fidelity assertion where modes do not exist ([03ae195](https://github.com/buchenberg/yaah/commit/03ae1953f0cab10e1fc1641ff3979406b3adb179))

## [0.115.0](https://github.com/buchenberg/yaah/compare/v0.114.2...v0.115.0) (2026-10-29)


### Features

* **container:** retain proposals in container sessions ([67d94de](https://github.com/buchenberg/yaah/commit/67d94de25e919280669a455b83beb5b2c40335ce))


### Bug Fixes

* **container:** session select releases capture; avoid chmod; worldinfo ([3b057c6](https://github.com/buchenberg/yaah/commit/3b057c6dd435ed1319e8bcebeb633ce3ed3b09f6))
* **doctor:** resolve proposal overrides in container sessions; guard session release ([56b8b05](https://github.com/buchenberg/yaah/commit/56b8b05ab6fc5df8e1705be38894f9aed2e4aa0f))

## [0.114.2](https://github.com/buchenberg/yaah/compare/v0.114.1...v0.114.2) (2026-10-29)


### Documentation

* fix stale claims from the 2026-06 doc audit (P1 batch) ([72c2486](https://github.com/buchenberg/yaah/commit/72c2486aed7d6fad084ea3cef6bbce5ec5ca1dec))
* fix stale claims from the 2026-06 doc audit (P1 batch) ([2120b08](https://github.com/buchenberg/yaah/commit/2120b0806e8140836fc2a63bccb7a6b5c1397115))

## [0.114.1](https://github.com/buchenberg/yaah/compare/v0.114.0...v0.114.1) (2026-10-29)


### Documentation

* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([9ab910f](https://github.com/buchenberg/yaah/commit/9ab910f6715ec0ed800f6475b3d1e23ca67fae13))
* **readme:** add diagrams for sessions, lanes, and dispatch worlds ([95a4fcb](https://github.com/buchenberg/yaah/commit/95a4fcb35b63a02e8b7a5ecfae9675487fdf3275))

## [0.114.0](https://github.com/buchenberg/yaah/compare/v0.113.0...v0.114.0) (2026-10-29)


### Features

* **jail:** enable macOS Seatbelt containment ([2b3c02e](https://github.com/buchenberg/yaah/commit/2b3c02eceb953c3425ccfb5217459394869d044a))


### Tests

* **parity:** pin landlock and winacl versions too ([ae62f9d](https://github.com/buchenberg/yaah/commit/ae62f9df57efef9734eec2dc210e2b7739cd3b8d))

## [0.113.0](https://github.com/buchenberg/yaah/compare/v0.112.0...v0.113.0) (2026-10-29)


### Features

* **ui:** surface workspace and dispatch world in every UI ([5feda39](https://github.com/buchenberg/yaah/commit/5feda397f6e6c8072334f504c7528a28a692fe6f))
* **ui:** surface workspace and dispatch world in every UI ([ca3b3f1](https://github.com/buchenberg/yaah/commit/ca3b3f1cf68a10e68fd204e824943c68595ae8b5))


### Bug Fixes

* **ui:** address PR review — background world seeding, report-lane fidelity ([82fea96](https://github.com/buchenberg/yaah/commit/82fea969ad1a942d5a2e0d0b314e061097f9f883))
* **web:** keep the dispatch world on the start frame only ([42873d2](https://github.com/buchenberg/yaah/commit/42873d2b739bb03c0f1b6af25a6e9f7887eb145a))

## [0.112.0](https://github.com/buchenberg/yaah/compare/v0.111.0...v0.112.0) (2026-10-29)


### Features

* **container:** sibling report worlds in container sessions ([2f80b38](https://github.com/buchenberg/yaah/commit/2f80b387d8c7bbe05f4e6b6807b9f4fdf88c0338))
* **container:** sibling report worlds in container sessions ([2341831](https://github.com/buchenberg/yaah/commit/2341831b6f69ca3abfcf343ae1412ca3895f645d))


### Bug Fixes

* **container:** bound the serialized capture release ([e9700de](https://github.com/buchenberg/yaah/commit/e9700deb8bd36d93b16a5cc67d11fbab6b44a145))
* **container:** make container-session sibling worlds reachable ([b91d39d](https://github.com/buchenberg/yaah/commit/b91d39d34f812c19fd19a6a57db82432315b350b))
* **container:** only degrade unavailable worlds; restore dispatch docs ([b587af6](https://github.com/buchenberg/yaah/commit/b587af687c58c4a958ac287cb00ee7de9a1fe0e1))
* **container:** policy fallback, synchronized capture, lane docs ([a4cbabb](https://github.com/buchenberg/yaah/commit/a4cbabba4a49c5ac87c2b156ed49ed631db66511))
* **container:** probe capture releasability before capturing ([ea603b6](https://github.com/buchenberg/yaah/commit/ea603b6851e513c70115c0e59a1737e4b471a060))
* **container:** require a releasable capture for isolated session backends ([848acdf](https://github.com/buchenberg/yaah/commit/848acdf14deef34245da9379856886c27faa7441))
* **container:** serialize capture release and join create failures ([f0b86f0](https://github.com/buchenberg/yaah/commit/f0b86f0eef84c4bc45fa2ef3fa5702c67d2b522e))

## [0.111.0](https://github.com/buchenberg/yaah/compare/v0.110.1...v0.111.0) (2026-10-29)


### Features

* **container:** durable proposals, per-role doctor, container pruning ([af7bd47](https://github.com/buchenberg/yaah/commit/af7bd47fabb816a9463e6ea7c23be472ec28665a))
* **container:** durable proposals, per-role doctor, container pruning ([2b36061](https://github.com/buchenberg/yaah/commit/2b36061fb48557dceba66d51011d2c6641db8055))


### Bug Fixes

* **container:** address review — pausing is live, role lanes, rehydrate warnings ([775fb31](https://github.com/buchenberg/yaah/commit/775fb3142b084b400b7f9cb2df374de461b34fd7))
* **doctor:** load the role registry before per-role world checks ([f0538c6](https://github.com/buchenberg/yaah/commit/f0538c609cf6244989d07be1df3cfdbc9e396659))

## [0.110.1](https://github.com/buchenberg/yaah/compare/v0.110.0...v0.110.1) (2026-10-29)


### Tests

* **container:** assert dispatch teardown in the live lane ([e5e01a8](https://github.com/buchenberg/yaah/commit/e5e01a8eff740d24ef9bab2cf69aec24afbe8a6e))
* **container:** drop the unreachable warning assertion ([f437e8f](https://github.com/buchenberg/yaah/commit/f437e8f46dbd9df1f5707d7011f6791b6595ce17))
* **container:** live dispatch-container proposal lane ([f950681](https://github.com/buchenberg/yaah/commit/f950681089f71befec8914c8b4fc21a0101785ea))
* **container:** live dispatch-container proposal lane ([ad1c2f7](https://github.com/buchenberg/yaah/commit/ad1c2f78a8034ddfc99c3f37ac7d6b83a9b7f378))

## [0.110.0](https://github.com/buchenberg/yaah/compare/v0.109.0...v0.110.0) (2026-10-29)


### Features

* **container:** settle container proposals as a GitDelta manifest ([a64a30e](https://github.com/buchenberg/yaah/commit/a64a30ef0bb070b1928e27a255389d96cfc0aa3e))
* **container:** settle proposals as a GitDelta manifest ([58c1410](https://github.com/buchenberg/yaah/commit/58c1410fb8dbe5d8a1336f206f04f47c7007d446))


### Bug Fixes

* **container-settlement:** basis-aware apply + doc accuracy ([9713706](https://github.com/buchenberg/yaah/commit/9713706198634443fce54fcec4e1055583d1f925))
* **dispatch-world:** gate proposal containers and refuse restrictive egress ([72f595d](https://github.com/buchenberg/yaah/commit/72f595d8a2162c668ba0f87ff9700921dc227b6c))
* **dispatch-world:** platform-honest egress test; tidy git_delta comments ([832641a](https://github.com/buchenberg/yaah/commit/832641a9d1a11b1fef06a3dd1d873d3a18a67ab0))
* **git-delta:** review fixes — backend precondition, Paths contract ([14620dc](https://github.com/buchenberg/yaah/commit/14620dc0e89cf3a2dff7bf52859b374a451e1afd))
* **git-delta:** Windows — fsync needs a writable handle; modes are a no-op ([618a3b2](https://github.com/buchenberg/yaah/commit/618a3b276d8c157fe66c178a83e497a64d6f533b))


### Tests

* **git-delta:** skip Unix mode assertions on Windows ([9079f16](https://github.com/buchenberg/yaah/commit/9079f169b9c2c9c2c61f076a36f7ccc213c8b6ba))

## [0.109.0](https://github.com/buchenberg/yaah/compare/v0.108.1...v0.109.0) (2026-10-29)


### Features

* **dispatch-world:** report-lane container worlds (yaah-ihfh.3) ([380db3e](https://github.com/buchenberg/yaah/commit/380db3ed5b42dc697a735ec63b0ae3c38161c7c2))
* **grants:** world-relative read/write grants to multi-root confinement (yaah-ihfh.2) ([203decb](https://github.com/buchenberg/yaah/commit/203decb7549e5ac4a2ec0332b42a17e8750ff5b7))
* **subagent:** dispatch worlds, world-relative grants, and the Shepherd parity ledger ([59373a2](https://github.com/buchenberg/yaah/commit/59373a2ab778d314bc96abaab05ffe9a68fd1758))
* **subagent:** dispatch-world ladder + parity ledger (yaah-ihfh) ([cd4b32c](https://github.com/buchenberg/yaah/commit/cd4b32cb8c4ffbf579dd3d4d5348ad5fe0533b33))


### Bug Fixes

* **dispatch-world:** review fixes — grants honesty, hint path, doctor ([51875a0](https://github.com/buchenberg/yaah/commit/51875a07d92621df8740cb93c7482accb6df739f))
* **grants:** review fixes — all-readonly means nothing writable ([dae97bb](https://github.com/buchenberg/yaah/commit/dae97bbd86d78ab0e34dfd1194d92948ceb7a74a))


### Documentation

* **parity:** pins for croft-dlb; the blocker is settlement wiring ([97282e5](https://github.com/buchenberg/yaah/commit/97282e55008a7aefbf74ce1a8fe1e619d910ae28))
* **test:** review fixes — WithWritableRoots semantics, assert refusal ([c438050](https://github.com/buchenberg/yaah/commit/c4380505f37d83204fd646f40f476d6e3186b42c))

## [0.108.1](https://github.com/buchenberg/yaah/compare/v0.108.0...v0.108.1) (2026-10-28)


### Bug Fixes

* **providers:** stop sending cache_control to providers that reject it ([5a44d54](https://github.com/buchenberg/yaah/commit/5a44d54349bd526742293d0dbc91322f423af583))
* **providers:** stop sending cache_control to providers that reject it ([5b96626](https://github.com/buchenberg/yaah/commit/5b96626f6d98b63eecbb47ca79ed60b410c0054f))

## [0.108.0](https://github.com/buchenberg/yaah/compare/v0.107.2...v0.108.0) (2026-10-28)


### Features

* **workspace:** record accepted container changes as typed trace effects ([b93975c](https://github.com/buchenberg/yaah/commit/b93975cb2d4675f0e46445726bdbc1cfc3b8a0f1))
* **workspace:** record accepted container changes as typed trace effects ([5515fa4](https://github.com/buchenberg/yaah/commit/5515fa49b4881d95ca5d58b887ac64a43ea0fd3e))


### Bug Fixes

* **workspace:** review fixes — consume the approval, lock the sink, sharpen two tests ([670a418](https://github.com/buchenberg/yaah/commit/670a4185db8b873ddf02ba04092d7776a4a267ae))
* **workspace:** review fixes — say "unknown" not "0", and make the sink lock real ([6b6725a](https://github.com/buchenberg/yaah/commit/6b6725a3e5ec2278de0dc9c906f98646c92073b4))

## [0.107.2](https://github.com/buchenberg/yaah/compare/v0.107.1...v0.107.2) (2026-10-28)


### Bug Fixes

* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([5f89845](https://github.com/buchenberg/yaah/commit/5f89845429134c9d0b11fab7b91317da116634ee))
* enforcement by construction — Workspace-only FS access, argument-aware danger, SSRF/traversal guards ([85a3ef9](https://github.com/buchenberg/yaah/commit/85a3ef97fb358a787d75a0c370ebd083b138f115))
* **tools:** stop treating --abbrev as a value flag for branch ([ce83abe](https://github.com/buchenberg/yaah/commit/ce83abe37ee1858f48781fd94f8aea0e6dd47dea))

## [0.107.1](https://github.com/buchenberg/yaah/compare/v0.107.0...v0.107.1) (2026-10-28)


### Bug Fixes

* **workspace:** mode changes made in a container session survive accept ([e998e9b](https://github.com/buchenberg/yaah/commit/e998e9b39e56ce6a18a9d9e2b193f97f00d97515))
* **workspace:** never impose a guessed mode on the host during apply-out ([9782c0d](https://github.com/buchenberg/yaah/commit/9782c0d46d97c7e31b2ecc52a64009f162460f7c))


### Tests

* **workspace:** actually pin the modeFromSandbox gate ([9587152](https://github.com/buchenberg/yaah/commit/958715246ae035e4c42a610105e1d682d0576cf1))
* **workspace:** read the symlink mode instead of assuming Linux's 0777 ([c6c477b](https://github.com/buchenberg/yaah/commit/c6c477bc539806c32fa483a0d1a825fa7a4ff630))
* **workspace:** skip the mode-fidelity assertion where modes do not exist ([03ae195](https://github.com/buchenberg/yaah/commit/03ae1953f0cab10e1fc1641ff3979406b3adb179))

## [0.107.0](https://github.com/buchenberg/yaah/compare/v0.106.3...v0.107.0) (2026-10-28)


### Features

* **workspace:** route the container lane through the goatherd sandbox seam ([3e9a7e9](https://github.com/buchenberg/yaah/commit/3e9a7e9a71ff376d8296b19bde1a0fc545078202))

## [0.106.3](https://github.com/buchenberg/yaah/compare/v0.106.2...v0.106.3) (2026-10-27)


### Bug Fixes

* **providers:** accept signature-only 400s as replay rejections ([1d07fd3](https://github.com/buchenberg/yaah/commit/1d07fd39731cf7e26958f9ec4dfe2f4c40ed72f6))
* **providers:** replay unsigned thinking as a thinking block, not text ([c82c3d2](https://github.com/buchenberg/yaah/commit/c82c3d20c5adf2638ff898d3451742eccb6c3ac5))
* **providers:** require invalid_request_error for signature-only fallbacks ([adfb819](https://github.com/buchenberg/yaah/commit/adfb8197514917c6b00908486977e1ead455e80e))
* **providers:** tighten the replay-rejection match to replayed thinking ([d4fc745](https://github.com/buchenberg/yaah/commit/d4fc745da1c09c167de0d95026d41f6f429b484a))
* **providers:** treat code-less signature 400s as replay rejections ([7f0841f](https://github.com/buchenberg/yaah/commit/7f0841fe7389a9dc4c336bbcb198cb2304313b99))

## [0.106.2](https://github.com/buchenberg/yaah/compare/v0.106.1...v0.106.2) (2026-10-27)


### Bug Fixes

* **tui:** mirror the prompt_caching knob in the pane; correct the sub-agent doc list ([35b1731](https://github.com/buchenberg/yaah/commit/35b173160becd233b5aac014d56a46f738055a4c))
* **tui:** show the resolved middleware pipeline in the info pane ([f466a3f](https://github.com/buchenberg/yaah/commit/f466a3f4f3c4c3c53667e42c762bb6ad96e22983))
* **tui:** show the resolved middleware pipeline in the info pane ([e62bddd](https://github.com/buchenberg/yaah/commit/e62bddd30f9418257edbe548f6d936f952d55481))

## [0.106.1](https://github.com/buchenberg/yaah/compare/v0.106.0...v0.106.1) (2026-10-27)


### Bug Fixes

* **tools:** memory/skill retrieval honesty — label the path, surface degradation ([4b63abd](https://github.com/buchenberg/yaah/commit/4b63abdd7c1e6bf821fe8e0e208fdaf2e3bc1c64))

## [0.106.0](https://github.com/buchenberg/yaah/compare/v0.105.2...v0.106.0) (2026-10-27)


### Features

* /fix: prefixes. ([32ccaa2](https://github.com/buchenberg/yaah/commit/32ccaa29883b4839595bf530e23f4ad88a9bfda6))

## [0.105.2](https://github.com/buchenberg/yaah/compare/v0.105.1...v0.105.2) (2026-10-27)


### Bug Fixes

* **tools:** session-scoped proposal registry, honest teardown/wait/cancel reporting ([79f7a84](https://github.com/buchenberg/yaah/commit/79f7a8436710e867c6cf557794b56712ed49519a))
* **tools:** session-scoped proposal registry, honest teardown/wait/cancel reporting ([fa38f6b](https://github.com/buchenberg/yaah/commit/fa38f6b591c438243df4bb3b6c3b76f04ff5e635))

## [0.105.1](https://github.com/buchenberg/yaah/compare/v0.105.0...v0.105.1) (2026-10-27)


### Bug Fixes

* **tools:** address review — export before Settle, sanitize id, wire Outcome ([b5f5e1e](https://github.com/buchenberg/yaah/commit/b5f5e1e148c42c03bac53b99e699a272feca5057))
* **tools:** typed Outcome for settle verbs — release honesty ([96ce841](https://github.com/buchenberg/yaah/commit/96ce841d41708e77f1ae720d47e7ad1fba03e328))
* **tools:** typed Outcome for settle verbs — release honesty ([0d36c78](https://github.com/buchenberg/yaah/commit/0d36c786f2ca03d19edadd9ab161eb2a4ba3f024))

## [0.105.0](https://github.com/buchenberg/yaah/compare/v0.104.3...v0.105.0) (2026-10-27)


### Features

* **acp:** ID-addressed compaction updates (compaction_update + compaction_summary_chunk) ([4d9dd5b](https://github.com/buchenberg/yaah/commit/4d9dd5b94d6179d89c95412a9b98fafb486a1029))

## [0.104.3](https://github.com/buchenberg/yaah/compare/v0.104.2...v0.104.3) (2026-10-26)


### Bug Fixes

* **acp:** advertise the model picker on session/new and session/load ([#586](https://github.com/buchenberg/yaah/issues/586)) ([db160be](https://github.com/buchenberg/yaah/commit/db160be292774f580227e1ce1b2d05acd52a80fc))

## [0.104.2](https://github.com/buchenberg/yaah/compare/v0.104.1...v0.104.2) (2026-10-26)


### Bug Fixes

* **cli:** join memory args, document '--' boundaries, scope agent flags, unify serve ([#587](https://github.com/buchenberg/yaah/issues/587)) ([e8d57d2](https://github.com/buchenberg/yaah/commit/e8d57d2981f8c28ec32c94402925811f9a97e711))

## [0.104.1](https://github.com/buchenberg/yaah/compare/v0.104.0...v0.104.1) (2026-10-26)


### Bug Fixes

* **acp:** report turn-budget stops and explain stripped tools ([#584](https://github.com/buchenberg/yaah/issues/584)) ([bb4213f](https://github.com/buchenberg/yaah/commit/bb4213f2dfb1f53e7aa9b81d9fadacc67cd2e591))

## [0.104.0](https://github.com/buchenberg/yaah/compare/v0.103.3...v0.104.0) (2026-10-26)


### Features

* ACP model picker via configOptions and session/set_config_option ([#582](https://github.com/buchenberg/yaah/issues/582)) ([d72041e](https://github.com/buchenberg/yaah/commit/d72041ea90fa07b1035b25164545ed25875af507))

## [0.103.3](https://github.com/buchenberg/yaah/compare/v0.103.2...v0.103.3) (2026-10-26)


### CI / Build

* **release:** recover release assets after a failed release run ([#580](https://github.com/buchenberg/yaah/issues/580)) ([c5e84fa](https://github.com/buchenberg/yaah/commit/c5e84fa8e21a9ef59977ba6cebbe8db75bfc236b))

## [0.103.2](https://github.com/buchenberg/yaah/compare/v0.103.1...v0.103.2) (2026-10-26)


### Bug Fixes

* **llm:** accept all DSML attribute spellings and flush held tails ([#578](https://github.com/buchenberg/yaah/issues/578)) ([8c28569](https://github.com/buchenberg/yaah/commit/8c28569fc4f9b4d035a4cf1593636731d7e69cea))

## [0.103.1](https://github.com/buchenberg/yaah/compare/v0.103.0...v0.103.1) (2026-10-26)


### Bug Fixes

* **llm:** recover variant DSML tool calls and reject unparsable blocks ([#576](https://github.com/buchenberg/yaah/issues/576)) ([d530568](https://github.com/buchenberg/yaah/commit/d5305681183c278606383bd6cd0da2149ea39788))

## [0.103.0](https://github.com/buchenberg/yaah/compare/v0.102.3...v0.103.0) (2026-10-26)


### Features

* **memory:** reachable session atoms, promotion, and supersession ([#574](https://github.com/buchenberg/yaah/issues/574)) ([665a5f7](https://github.com/buchenberg/yaah/commit/665a5f7a2d3b74fe6850fda972082727d426dbdc))

## [0.102.3](https://github.com/buchenberg/yaah/compare/v0.102.2...v0.102.3) (2026-10-23)


### Bug Fixes

* **tui:** complete colon commands, add typeahead, stop from any focus ([73b67dd](https://github.com/buchenberg/yaah/commit/73b67ddcb62c669e4a26a7e861696c730a53da38))

## [0.102.2](https://github.com/buchenberg/yaah/compare/v0.102.1...v0.102.2) (2026-10-23)


### Bug Fixes

* **plans:** create exclusively and replace atomically ([#568](https://github.com/buchenberg/yaah/issues/568)) ([1495402](https://github.com/buchenberg/yaah/commit/14954029b2f29e661ff40af38e30d9c0378e1a99))
* **plans:** stop Edit from deleting unmodelled frontmatter ([#570](https://github.com/buchenberg/yaah/issues/570)) ([2989065](https://github.com/buchenberg/yaah/commit/29890654b7f61b72a7901b6beeec7b3603088df1))
* **staticcheck:** say when the analyzer is too old for the toolchain ([#571](https://github.com/buchenberg/yaah/issues/571)) ([547061b](https://github.com/buchenberg/yaah/commit/547061be0280a5eef6d5139e33cf0f3885b54206))

## [0.102.1](https://github.com/buchenberg/yaah/compare/v0.102.0...v0.102.1) (2026-10-23)


### Bug Fixes

* **web:** accessibility, security headers, theming, and dead client paths ([#567](https://github.com/buchenberg/yaah/issues/567)) ([208beca](https://github.com/buchenberg/yaah/commit/208becadebbe08d98fabf9a27c211c6d296075f3))
* **web:** repair the wedged-input state machine (P1 cluster) ([#565](https://github.com/buchenberg/yaah/issues/565)) ([7d0b358](https://github.com/buchenberg/yaah/commit/7d0b35878a6e0a892460c13d3e21529b6ee66d0b))

## [0.102.0](https://github.com/buchenberg/yaah/compare/v0.101.2...v0.102.0) (2026-10-23)


### Features

* **acp:** registry readiness — authMethods, session registry, release archives ([#563](https://github.com/buchenberg/yaah/issues/563)) ([701dead](https://github.com/buchenberg/yaah/commit/701deadd7039cacea4da7e2b94b4105d7ca86711))

## [0.101.2](https://github.com/buchenberg/yaah/compare/v0.101.1...v0.101.2) (2026-10-22)


### Documentation

* rewrite README memory section — honest optimization framing ([#561](https://github.com/buchenberg/yaah/issues/561)) ([8143e1a](https://github.com/buchenberg/yaah/commit/8143e1aece88dc40d7accd3766b64a75f039670e))

## [0.101.1](https://github.com/buchenberg/yaah/compare/v0.101.0...v0.101.1) (2026-10-22)


### Bug Fixes

* **consolidate:** dedupe atoms against existing memory before writing ([#559](https://github.com/buchenberg/yaah/issues/559)) ([03258a9](https://github.com/buchenberg/yaah/commit/03258a9824923ead1a08ede178d095ea5a96baac))

## [0.101.0](https://github.com/buchenberg/yaah/compare/v0.100.0...v0.101.0) (2026-10-22)


### Features

* **agent:** light/deep sleep policy — throttle the deep-sleep fork ([#557](https://github.com/buchenberg/yaah/issues/557)) ([ec7ebeb](https://github.com/buchenberg/yaah/commit/ec7ebebfc6728c971b33ed890dd02b03048e1bd9))

## [0.100.0](https://github.com/buchenberg/yaah/compare/v0.99.0...v0.100.0) (2026-10-22)


### Features

* **memory:** P4 introspection — memory/skill stats + learning journey view ([#555](https://github.com/buchenberg/yaah/issues/555)) ([dce8811](https://github.com/buchenberg/yaah/commit/dce88110eb0061eb3a21546b52bcf41ad8b78d0f))

## [0.99.0](https://github.com/buchenberg/yaah/compare/v0.98.0...v0.99.0) (2026-10-22)


### Features

* **memory:** hygiene loop — prune dead session + stale compaction atoms ([#553](https://github.com/buchenberg/yaah/issues/553)) ([b9fb77c](https://github.com/buchenberg/yaah/commit/b9fb77c7797b1c629be8026cfaa75b79968b6dc3))

## [0.98.0](https://github.com/buchenberg/yaah/compare/v0.97.0...v0.98.0) (2026-10-22)


### Features

* **memory:** P3 — explicit scope tiers + deep-sleep consolidator dispatch ([#551](https://github.com/buchenberg/yaah/issues/551)) ([954cacf](https://github.com/buchenberg/yaah/commit/954cacf788fe5c5ea7b19e13dd6ed45117d6f216))

## [0.97.0](https://github.com/buchenberg/yaah/compare/v0.96.1...v0.97.0) (2026-10-22)


### Features

* **agent:** consolidate middleware P0 — cadence-driven nudge (yaah-u4r) ([#547](https://github.com/buchenberg/yaah/issues/547)) ([e63fd7c](https://github.com/buchenberg/yaah/commit/e63fd7c59055c038ee53d534686f12b8ac40018d))
* **skill:** lifecycle tracking — provenance, usage, archive-not-delete, ledger (P1) ([#549](https://github.com/buchenberg/yaah/issues/549)) ([bd6968f](https://github.com/buchenberg/yaah/commit/bd6968fe026461f4902682d1c152b5a385775c37))
* **skill:** P2 guardrails — schema validation, description limits, security scan, recursion guard ([#550](https://github.com/buchenberg/yaah/issues/550)) ([44ac809](https://github.com/buchenberg/yaah/commit/44ac809ad33651f5dde4171bd14328a9b719f9b4))


### Documentation

* **agent:** compaction-as-sleep design note (yaah-u4r) ([#546](https://github.com/buchenberg/yaah/issues/546)) ([6ee7333](https://github.com/buchenberg/yaah/commit/6ee7333edb018c679c8e1ec20509bdcd4fb140a5))

## [0.96.1](https://github.com/buchenberg/yaah/compare/v0.96.0...v0.96.1) (2026-10-22)


### Bug Fixes

* **sessions:** normalize the legacy --resume &lt;id&gt; form on every surface ([24b88c3](https://github.com/buchenberg/yaah/commit/24b88c334e74d909b42779046dfb02d037dc9e3a))
* **sessions:** normalize the legacy --resume &lt;id&gt; form on every surface ([3e1f84d](https://github.com/buchenberg/yaah/commit/3e1f84d2bc97aec04cf089994b39ca18fe12ecce))
* **sessions:** review round on the resume argv splice ([652040f](https://github.com/buchenberg/yaah/commit/652040ffa9e337e3a08f43b4629fed6eb617144e))


### Documentation

* drop the dangling clause in readPickerLine's contract ([49607f5](https://github.com/buchenberg/yaah/commit/49607f5cf21f577007b07d1075eec779c3795c81))

## [0.96.0](https://github.com/buchenberg/yaah/compare/v0.95.0...v0.96.0) (2026-10-22)


### Features

* **sessions:** interactive --resume picker + web /api/sessions ([263f8f0](https://github.com/buchenberg/yaah/commit/263f8f08bf0b39392d622bc864e94ea5f5eec052))


### Bug Fixes

* **sessions:** review round + Windows CI for the resume picker and /api/sessions ([c31154b](https://github.com/buchenberg/yaah/commit/c31154b7f37b32639fe80f1ba3c74034f753315d))

## [0.95.0](https://github.com/buchenberg/yaah/compare/v0.94.0...v0.95.0) (2026-10-22)


### Features

* **acp:** session_info_update on the session title transition ([ee17f04](https://github.com/buchenberg/yaah/commit/ee17f0409cb15ba6292d5b8b9b44f8e3f4ea6652))
* **acp:** session_info_update on the session title transition ([fbb49ba](https://github.com/buchenberg/yaah/commit/fbb49ba8529b48e6e67ff45bee057d87e5c4afc3))


### Bug Fixes

* **acp:** review-round fixes for session_info_update ([eb4ed35](https://github.com/buchenberg/yaah/commit/eb4ed35e479eed5fada2d15d8f1e659a0d4d6f86))

## [0.94.0](https://github.com/buchenberg/yaah/compare/v0.93.0...v0.94.0) (2026-10-22)


### Features

* ACP v1 session lifecycle and cross-view session surface ([085b727](https://github.com/buchenberg/yaah/commit/085b727afb850977932160f72986f35147b2f032))
* **acp:** session resume/list/close/delete over the shared session store ([8083388](https://github.com/buchenberg/yaah/commit/8083388329dc45b7e4399b72645885329f68afb5))
* **cli:** yaah sessions to list and delete stored conversations ([0734679](https://github.com/buchenberg/yaah/commit/0734679a950a67c1b4d6d31db963acf5cd028b1c))
* **memory:** session titles, activity timestamps, paged list and delete ([776ac84](https://github.com/buchenberg/yaah/commit/776ac84369ecf124cb9b366fba7c63b8dfad0616))


### Bug Fixes

* **acp:** shared canonical filter, unwired-delete ordering, portable tests ([e4407a0](https://github.com/buchenberg/yaah/commit/e4407a0cf5782883d6cbebcad22ddf499cba34a7))
* **memory:** stamp the floor version outside the repair transaction ([cee06c9](https://github.com/buchenberg/yaah/commit/cee06c91417f18e7ad6af3d8b1264edc446ba8d3))
* **memory:** transactional delete, one-shot backfill, NULL-tolerant legacy reads ([f554926](https://github.com/buchenberg/yaah/commit/f554926913fb4386b26a3de21711f9e7dbc69968))
* **memory:** version-gated self-healing backfill ([c56eb23](https://github.com/buchenberg/yaah/commit/c56eb235db722828c5272f63b0bdb1b2c6a832b4))


### Documentation

* **acp:** session lifecycle surface (resume/list/close/delete) ([d5d143e](https://github.com/buchenberg/yaah/commit/d5d143e0f5be9067f6848bea630f1238caae9241))

## [0.93.0](https://github.com/buchenberg/yaah/compare/v0.92.0...v0.93.0) (2026-10-22)


### Features

* **acp:** resolve MCP server commands and enforce absolute session cwd ([bee8e7a](https://github.com/buchenberg/yaah/commit/bee8e7a237f8f515fed7778a3a2ce9e80b6a37c6))


### Bug Fixes

* address review findings on memory drain and ACP multi-session ([3d56b28](https://github.com/buchenberg/yaah/commit/3d56b28add6744c177e64db79b4cf98bad42e515))
* **memory:** drain in-flight embedding writes before closing DB ([ca19d18](https://github.com/buchenberg/yaah/commit/ca19d186bd5d8a924005acc8e349b1c5d6f35133))

## [0.92.0](https://github.com/buchenberg/yaah/compare/v0.91.0...v0.92.0) (2026-10-21)


### Features

* **acp:** support session/load so a client can resume a session across processes ([00abacf](https://github.com/buchenberg/yaah/commit/00abacf38a7816e69248317dc889c607090775af))
* **acp:** support session/load so a client can resume across processes ([9306523](https://github.com/buchenberg/yaah/commit/9306523da4f719ce76e6ddfbbf9cbf0193c63e20))


### Bug Fixes

* **acp:** second review round - background markers, close outside lock, guarded reads ([ea7a7e8](https://github.com/buchenberg/yaah/commit/ea7a7e823351bc020ef66f5a5d1dfb31aade5d33))
* **acp:** skip internal user-role rows on replay; guard History writers; doc fixes ([2773488](https://github.com/buchenberg/yaah/commit/2773488f00cc08298a1d620aadde76b04d4cbfa1))
* **acp:** tolerate clients that omit clientInfo in initialize ([5e7d092](https://github.com/buchenberg/yaah/commit/5e7d092b34f59e72fdf73daa07590778056d602b))
* **session:** read messages/msgIdx under RLock in loopBuilder ([9dceb7d](https://github.com/buchenberg/yaah/commit/9dceb7dac7500c709f64412155d6a8e8a80caa99))

## [0.91.0](https://github.com/buchenberg/yaah/compare/v0.90.0...v0.91.0) (2026-10-21)


### Features

* **acp:** replace the homemade ACP surface with Agent Client Protocol v1 ([3d81886](https://github.com/buchenberg/yaah/commit/3d81886d0b1089aee2a49650444b3601576256d5))


### Bug Fixes

* **acp:** bound the shutdown join and clarify truncate docs ([38de6f1](https://github.com/buchenberg/yaah/commit/38de6f132f9663605f745c965bfe8290ebc5d24c))

## [0.90.0](https://github.com/buchenberg/yaah/compare/v0.89.2...v0.90.0) (2026-10-21)


### Features

* **sandbox:** confine retained dispatches on Windows via winacl ([#512](https://github.com/buchenberg/yaah/issues/512)) ([575f5fe](https://github.com/buchenberg/yaah/commit/575f5fecb2d7aa1903109f1535f3bc2ad020ea53))

## [0.89.2](https://github.com/buchenberg/yaah/compare/v0.89.1...v0.89.2) (2026-10-21)


### Bug Fixes

* **runner:** the isolated lane's Go check uses the project root ([#511](https://github.com/buchenberg/yaah/issues/511)) ([d01bf27](https://github.com/buchenberg/yaah/commit/d01bf277f32836c785c4c746c54243205002df68))


### Performance Improvements

* **roles:** trim the built-in sub-agent tool belts and gate them on the environment ([#509](https://github.com/buchenberg/yaah/issues/509)) ([3c3142a](https://github.com/buchenberg/yaah/commit/3c3142a4f351949d7d633d95575c0fa8f2729974))

## [0.89.1](https://github.com/buchenberg/yaah/compare/v0.89.0...v0.89.1) (2026-10-20)


### Bug Fixes

* **tools:** keep the belt notice name-free and stop the typo check false-flagging ([#506](https://github.com/buchenberg/yaah/issues/506)) ([ff4ced8](https://github.com/buchenberg/yaah/commit/ff4ced8b48bb5f6acfb493559c804e3f0edf955e))

## [0.89.0](https://github.com/buchenberg/yaah/compare/v0.88.4...v0.89.0) (2026-10-20)


### Features

* **tools:** a tool belt the registry enforces at registration ([#504](https://github.com/buchenberg/yaah/issues/504)) ([8ab48b2](https://github.com/buchenberg/yaah/commit/8ab48b247d4ca383d331aa39a030b2a4b62e7edc))

## [0.88.4](https://github.com/buchenberg/yaah/compare/v0.88.3...v0.88.4) (2026-10-20)


### Performance Improvements

* **prompts:** drop the tool quick-reference card from the system prompt ([#501](https://github.com/buchenberg/yaah/issues/501)) ([1fde0dc](https://github.com/buchenberg/yaah/commit/1fde0dcca9978d445c1cbe9d2cc12131b90a9f68))

## [0.88.3](https://github.com/buchenberg/yaah/compare/v0.88.2...v0.88.3) (2026-10-20)


### Performance Improvements

* **runner:** byte-stable sub-agent prompt prefix for fan-out caching ([#499](https://github.com/buchenberg/yaah/issues/499)) ([5d927a7](https://github.com/buchenberg/yaah/commit/5d927a7715d8b8f07aae18dba2bfa193940b5abb))

## [0.88.2](https://github.com/buchenberg/yaah/compare/v0.88.1...v0.88.2) (2026-10-20)


### Documentation

* **bench:** record the 2026-10-20 full coding-suite run ([#494](https://github.com/buchenberg/yaah/issues/494)) ([d40b0bd](https://github.com/buchenberg/yaah/commit/d40b0bd993ce841539068b305cf61d20b938f0d9))

## [0.88.1](https://github.com/buchenberg/yaah/compare/v0.88.0...v0.88.1) (2026-10-20)


### Documentation

* **bench:** record the first full minimal-suite run ([#493](https://github.com/buchenberg/yaah/issues/493)) ([c100519](https://github.com/buchenberg/yaah/commit/c100519c8abf1fd593a9bc9aee75426a5394c7bf))

## [0.88.0](https://github.com/buchenberg/yaah/compare/v0.87.4...v0.88.0) (2026-10-20)


### Features

* **delegate:** decouple output contract from dispatch substrate ([#476](https://github.com/buchenberg/yaah/issues/476)) ([0429d38](https://github.com/buchenberg/yaah/commit/0429d3816d98b09a4bbba7891948f2e87263be2d))

## [0.87.4](https://github.com/buchenberg/yaah/compare/v0.87.3...v0.87.4) (2026-10-20)


### Bug Fixes

* **supervision:** stop warning on first-time file writes ([#436](https://github.com/buchenberg/yaah/issues/436)) ([0b0db3d](https://github.com/buchenberg/yaah/commit/0b0db3dab475c9621ed6fa9187a279c456a07366))

## [0.87.3](https://github.com/buchenberg/yaah/compare/v0.87.2...v0.87.3) (2026-10-20)


### Bug Fixes

* **calculate:** reject non-finite and out-of-range int64 operands ([#433](https://github.com/buchenberg/yaah/issues/433)) ([468faab](https://github.com/buchenberg/yaah/commit/468faab300ca1d5ccb6f9bfe82258babd051ffe0))
* **calculate:** validate the shift count conversion too ([#435](https://github.com/buchenberg/yaah/issues/435)) ([4a41c6a](https://github.com/buchenberg/yaah/commit/4a41c6a429f6f4594f3dbcdbfcb7e5bac389cf67))

## [0.87.2](https://github.com/buchenberg/yaah/compare/v0.87.1...v0.87.2) (2026-10-20)


### Documentation

* **prompts:** state that shell commands already start in the cwd ([#430](https://github.com/buchenberg/yaah/issues/430)) ([9acd085](https://github.com/buchenberg/yaah/commit/9acd085703ade2f50d2ce615d7067fad3da0336b))

## [0.87.1](https://github.com/buchenberg/yaah/compare/v0.87.0...v0.87.1) (2026-10-20)


### Bug Fixes

* make context compaction fire and persist in one-shot runs ([#428](https://github.com/buchenberg/yaah/issues/428)) ([71717ef](https://github.com/buchenberg/yaah/commit/71717ef09357f71618ca80e0b2e0832da63409d4))

## [0.87.0](https://github.com/buchenberg/yaah/compare/v0.86.2...v0.87.0) (2026-10-20)


### Features

* add evidence guard for stale exploration ([#425](https://github.com/buchenberg/yaah/issues/425)) ([6852c07](https://github.com/buchenberg/yaah/commit/6852c07e1103fe25ca98caaf333a5533f5a2e0ff))

## [0.86.2](https://github.com/buchenberg/yaah/compare/v0.86.1...v0.86.2) (2026-10-20)


### Bug Fixes

* display cache-inclusive context usage for Anthropic-shaped providers ([#419](https://github.com/buchenberg/yaah/issues/419)) ([842ee62](https://github.com/buchenberg/yaah/commit/842ee622ca29a96c5236bd0de8fc45c2a2532f7c))
* guard process status reads with a mutex ([#421](https://github.com/buchenberg/yaah/issues/421)) ([ef4703d](https://github.com/buchenberg/yaah/commit/ef4703d0d0418f6dd88def00678c758b8effd4a5))
* mint unique process ids under concurrent starts ([#422](https://github.com/buchenberg/yaah/issues/422)) ([217f656](https://github.com/buchenberg/yaah/commit/217f6568e754e6513494d9195394f213236944e7))
* preserve unknown role frontmatter keys on edit ([#423](https://github.com/buchenberg/yaah/issues/423)) ([a3bc524](https://github.com/buchenberg/yaah/commit/a3bc52459ccfa83e6a8a2ca5e4a16e76917deb53))
* reject path traversal in plan names ([#420](https://github.com/buchenberg/yaah/issues/420)) ([e241d87](https://github.com/buchenberg/yaah/commit/e241d876d24210b65f1c1c39f0a1ccb344223b47))

## [0.86.1](https://github.com/buchenberg/yaah/compare/v0.86.0...v0.86.1) (2026-10-20)


### Bug Fixes

* **web:** improve accessibility, markdown spacing, and theme consistency ([#407](https://github.com/buchenberg/yaah/issues/407)) ([41e881d](https://github.com/buchenberg/yaah/commit/41e881d6e0740586a3a173c63e2ef4a3bf9a2b65))

## [0.86.0](https://github.com/buchenberg/yaah/compare/v0.85.2...v0.86.0) (2026-10-20)


### Features

* **tui:** bump tviewmd to v0.3.1 ([#408](https://github.com/buchenberg/yaah/issues/408)) ([97019b4](https://github.com/buchenberg/yaah/commit/97019b4b37db971e2faa3e76a6fa86ea431bc81f))

## [0.85.2](https://github.com/buchenberg/yaah/compare/v0.85.1...v0.85.2) (2026-10-20)


### Bug Fixes

* **tui:** bump tviewmd to v0.3.0 ([#404](https://github.com/buchenberg/yaah/issues/404)) ([86f0703](https://github.com/buchenberg/yaah/commit/86f07034e0a610654a27ded7dea60a318533da82))

## [0.85.1](https://github.com/buchenberg/yaah/compare/v0.85.0...v0.85.1) (2026-10-20)


### Bug Fixes

* **llm:** retry output-budget exhaustion with a doubled cap ([#400](https://github.com/buchenberg/yaah/issues/400)) ([9eeab58](https://github.com/buchenberg/yaah/commit/9eeab58b12cbf78ad1d5f8e06808ee266f9c7da5))
* **tui:** make between-run subagent delivery view-safe ([#403](https://github.com/buchenberg/yaah/issues/403)) ([0bc68c8](https://github.com/buchenberg/yaah/commit/0bc68c822296a06530e8d3f062edb9b2af2c1485))

## [0.85.0](https://github.com/buchenberg/yaah/compare/v0.84.0...v0.85.0) (2026-10-20)


### Features

* **tui:** show subagents only in the dedicated pane ([#401](https://github.com/buchenberg/yaah/issues/401)) ([893335d](https://github.com/buchenberg/yaah/commit/893335de43f42ac8acca639ffdb2bd61cc194313))

## [0.84.0](https://github.com/buchenberg/yaah/compare/v0.83.2...v0.84.0) (2026-10-20)


### Features

* **tui:** single-rune wide emoji for tool icons ([#397](https://github.com/buchenberg/yaah/issues/397)) ([a57f3eb](https://github.com/buchenberg/yaah/commit/a57f3eb06464e1522fc73d7e02ba5a0fc1bad3e9))

## [0.83.2](https://github.com/buchenberg/yaah/compare/v0.83.1...v0.83.2) (2026-10-19)


### Tests

* **tools:** give each speculation attempt distinct content ([#395](https://github.com/buchenberg/yaah/issues/395)) ([12219a1](https://github.com/buchenberg/yaah/commit/12219a1c862bda91e7f630f0cafbbd7c9111c7e2))

## [0.83.1](https://github.com/buchenberg/yaah/compare/v0.83.0...v0.83.1) (2026-10-19)


### Bug Fixes

* **providers:** make thinking mode config-authoritative and stop stripping it ([#392](https://github.com/buchenberg/yaah/issues/392)) ([46b350f](https://github.com/buchenberg/yaah/commit/46b350f5a9430f6796d0f8b9189870d36875f5c8))

## [0.83.0](https://github.com/buchenberg/yaah/compare/v0.82.2...v0.83.0) (2026-10-19)


### Features

* make shepherd tracing integral ([#390](https://github.com/buchenberg/yaah/issues/390)) ([ec4b639](https://github.com/buchenberg/yaah/commit/ec4b639c2bbb5ccd67a866839d2cd43734d1893b))

## [0.82.2](https://github.com/buchenberg/yaah/compare/v0.82.1...v0.82.2) (2026-10-19)


### Bug Fixes

* **tools:** psExecutable returns "" when no PowerShell is installed ([#387](https://github.com/buchenberg/yaah/issues/387)) ([9960736](https://github.com/buchenberg/yaah/commit/9960736026353e12e636d5405ea421e58504f484))

## [0.82.1](https://github.com/buchenberg/yaah/compare/v0.82.0...v0.82.1) (2026-10-19)


### Documentation

* **bench:** record Hermes coding-suite comparison ([592f802](https://github.com/buchenberg/yaah/commit/592f802d2008b2e18fee49309587795590ab0ee9))
* **bench:** record Hermes coding-suite comparison ([88485d6](https://github.com/buchenberg/yaah/commit/88485d678c8aa708d23ccc40645c912175f1cab4))

## [0.82.0](https://github.com/buchenberg/yaah/compare/v0.81.2...v0.82.0) (2026-10-17)


### Features

* **bench:** add orchestration Terminal-Bench suite and token splits ([08f5091](https://github.com/buchenberg/yaah/commit/08f5091c63ba644e6bcd4e2d8227c6af26b24841))
* **bench:** add orchestration Terminal-Bench suite and token splits ([aaa8958](https://github.com/buchenberg/yaah/commit/aaa8958f9a19b36fda823c75dbfabef0264619ee))


### Bug Fixes

* **bench:** address PR review on orchestration verifiers and usage accounting ([13b634c](https://github.com/buchenberg/yaah/commit/13b634c6f906aef60a11a466cbc974f9802007a9))
* **bench:** close remaining review nits ([93bd230](https://github.com/buchenberg/yaah/commit/93bd230a82ac48e3d5f0ce02a1730e4d1c9f7668))
* **bench:** require enforced confinement in orch-confinement ([5d0b51c](https://github.com/buchenberg/yaah/commit/5d0b51ce38f211628978604f5a8c1d6b64c21283))


### Code Refactoring

* **bench:** improve orchestration verifier security and accuracy ([6f601bb](https://github.com/buchenberg/yaah/commit/6f601bb92450cf9d8f0c8330a39e01441ab430b1))


### Documentation

* correct stale commands, defaults, and behavior claims ([6910359](https://github.com/buchenberg/yaah/commit/69103591429db4214335511a4e6661c35a60d521))
* correct who reviews sealed proposal diffs ([ef8ce9f](https://github.com/buchenberg/yaah/commit/ef8ce9fa04279b45414d56f195a3138e3ea9e4cd))
* update README formatting and orchestration descriptions ([2797796](https://github.com/buchenberg/yaah/commit/2797796447761deae935401c7216e706c7a6a8f4))


### Tests

* **bench:** fix orchestration task defects and record full-suite results ([ba41357](https://github.com/buchenberg/yaah/commit/ba41357f91e86ee904c7377c21989f4242b136a5))

## [0.81.2](https://github.com/buchenberg/yaah/compare/v0.81.1...v0.81.2) (2026-10-17)


### Bug Fixes

* attribute run timeouts and let compaction use the provider cap ([911e6b6](https://github.com/buchenberg/yaah/commit/911e6b685dc5616e90b29636382878b6076a4c3b))
* attribute timeouts to the dispatch budget ([ebda825](https://github.com/buchenberg/yaah/commit/ebda8254583d3ee484ea2b94bf10187b1fbf37c3))

## [0.81.1](https://github.com/buchenberg/yaah/compare/v0.81.0...v0.81.1) (2026-10-17)


### Bug Fixes

* default the OTLP endpoint to the HTTP port ([ec56785](https://github.com/buchenberg/yaah/commit/ec56785e0b1da0710f52506debd54abf0eee8e5c))
* strip quotes from plan frontmatter values ([c10b686](https://github.com/buchenberg/yaah/commit/c10b68666ed0ed7be0f9d6c3ef35e259b5362583))


### Documentation

* address review feedback on plans and runbooks ([f1c283f](https://github.com/buchenberg/yaah/commit/f1c283f9dc0924186fca2167a1e2e886e2579ab2))
* address the second review pass ([88be933](https://github.com/buchenberg/yaah/commit/88be933ada4250c31fa4b1811a856f1558656670))
* prepare documentation for 1.0 ([8f7ac3c](https://github.com/buchenberg/yaah/commit/8f7ac3c93006b1f237c74eaad7540485154fd078))
* remove completed plans and historical records ([a4b705e](https://github.com/buchenberg/yaah/commit/a4b705e2d54af4425db8710b73fe32976e692d71))
* rewrite README and audit reference docs for 1.0 ([af54589](https://github.com/buchenberg/yaah/commit/af54589d156f68e4624a2c1689ce8cc34ecfe5d5))

## [0.81.0](https://github.com/buchenberg/yaah/compare/v0.80.0...v0.81.0) (2026-10-17)


### Features

* surface sub-agent dispatch identity in prompts and errors ([b49f5a0](https://github.com/buchenberg/yaah/commit/b49f5a0f30db69e3d62d9e0dae73dd2a46af1038))


### Bug Fixes

* raise the output-token budget and attribute provider failures ([f8c3c51](https://github.com/buchenberg/yaah/commit/f8c3c51325886211e8f3c82eb6ad56bcdc3545e9))
* raise the output-token budget and classify exhaustion ([24ba883](https://github.com/buchenberg/yaah/commit/24ba8835f0d3ba5778e85869f090c8f59a11b68d))

## [0.80.0](https://github.com/buchenberg/yaah/compare/v0.79.13...v0.80.0) (2026-10-17)


### Features

* decode double-escaped edit arguments and explain snap-confine failures ([5f1a3d2](https://github.com/buchenberg/yaah/commit/5f1a3d236a705fb11971b5a5f34d0d06a6178753))
* decode double-escaped edit arguments and explain snap-confine failures ([1938d2e](https://github.com/buchenberg/yaah/commit/1938d2e38195c991fc794c55e9dfd90914d6c1e0))
* keep a timed-out sub-agent's partial output ([daa856d](https://github.com/buchenberg/yaah/commit/daa856ded8ae22e6e816bb556743efb38cc4f01a))
* keep a timed-out sub-agent's partial output ([3095adc](https://github.com/buchenberg/yaah/commit/3095adc38f76926c2335403dd7c1a6c2e45146e2))
* print memory entry IDs in the CLI ([281f372](https://github.com/buchenberg/yaah/commit/281f372452ea2cc3206a04ee71494957f9e3d7ad))
* print memory entry IDs in the CLI ([633667c](https://github.com/buchenberg/yaah/commit/633667c8eb6b6b81842ec15a1433d8b63e7788a0))
* report run status instead of a false green in go_test/staticcheck ([7075730](https://github.com/buchenberg/yaah/commit/7075730f30c1825ff1d3feb0e0fcc225151b86c0))
* report run status instead of a false green in go_test/staticcheck ([1795cac](https://github.com/buchenberg/yaah/commit/1795cac7402f191787b70f57e6a03f2c4bdcc6b8))

## [0.79.13](https://github.com/buchenberg/yaah/compare/v0.79.12...v0.79.13) (2026-10-17)


### Documentation

* finish the wiring-chain rename in architecture.md ([3592a75](https://github.com/buchenberg/yaah/commit/3592a75d1fbe51ae2779e37631c6d95e8c7546dd))
* point the dynamic delegate schema at delegate_schema.go ([60da262](https://github.com/buchenberg/yaah/commit/60da262b5fcfd645e9eaf6ba8787becd4c9d90b5))
* point the dynamic delegate schema at delegate_schema.go ([2feb13a](https://github.com/buchenberg/yaah/commit/2feb13a71f18bdd468c5f018aee4eecde45fd0ef))

## [0.79.12](https://github.com/buchenberg/yaah/compare/v0.79.11...v0.79.12) (2026-10-17)


### Documentation

* speculation is next, not in progress ([027758a](https://github.com/buchenberg/yaah/commit/027758a8ea776b926be1fcfbaa8b4fe9b71066de))
* speculation is the next item, not in progress ([cb808e2](https://github.com/buchenberg/yaah/commit/cb808e2a2ad2782e8b4753b9a68ad278b86dc3e1))

## [0.79.11](https://github.com/buchenberg/yaah/compare/v0.79.10...v0.79.11) (2026-10-17)


### Tests

* name the dispatch accounting test for what it now asserts ([9170a25](https://github.com/buchenberg/yaah/commit/9170a25c0125240d09524fea411ff96af1edd977))

## [0.79.10](https://github.com/buchenberg/yaah/compare/v0.79.9...v0.79.10) (2026-10-17)


### Bug Fixes

* an unset network policy is the config default, not a refusal ([2acaa76](https://github.com/buchenberg/yaah/commit/2acaa76fa9cf220590bc3118d41711675fa8ddcc))

## [0.79.9](https://github.com/buchenberg/yaah/compare/v0.79.8...v0.79.9) (2026-10-16)


### Bug Fixes

* **tests:** assert the shim against the escaper, and make escaping byte-wise ([2e4857d](https://github.com/buchenberg/yaah/commit/2e4857df2ff972a60496732d2889c0d674e101b1))
* **tests:** resolve the temp workdir the way the validator does ([5906f96](https://github.com/buchenberg/yaah/commit/5906f9646505de678ac57821ae5924869c01c0da))

## [0.79.8](https://github.com/buchenberg/yaah/compare/v0.79.7...v0.79.8) (2026-10-16)


### Bug Fixes

* **llm:** a closed errs must not discard a buffered finish chunk ([71f69a7](https://github.com/buchenberg/yaah/commit/71f69a77772a32e4494557f7e49cb31095a4f901))


### Documentation

* **llm:** note the end-of-stream contract on the closed-errs path ([1e4314b](https://github.com/buchenberg/yaah/commit/1e4314bf45f3940266983ee439e24cafa0fb13c5))

## [0.79.7](https://github.com/buchenberg/yaah/compare/v0.79.6...v0.79.7) (2026-10-16)


### Bug Fixes

* make the Phase 3 tests OS-portable ([ba7da8f](https://github.com/buchenberg/yaah/commit/ba7da8fd4b5d380c9baf4c43e34d62edf90f0cf4))

## [0.79.6](https://github.com/buchenberg/yaah/compare/v0.79.5...v0.79.6) (2026-10-16)


### Bug Fixes

* **llm,prompts:** recover attribute-style tool-call dialects, guard markup-only reports, gate prompts on real tool sets ([23db4c8](https://github.com/buchenberg/yaah/commit/23db4c8947012f924894a2d907915679e0f28517))

## [0.79.5](https://github.com/buchenberg/yaah/compare/v0.79.4...v0.79.5) (2026-10-16)


### Code Refactoring

* **memory:** ErrMemoryNotFound sentinel for not-found deletes/updates ([317a109](https://github.com/buchenberg/yaah/commit/317a109e0721cc133c4fb7ca73d681cf425ea57e))


### Tests

* **memory:** assert UpdateMemory not-found wraps ErrMemoryNotFound ([052aa44](https://github.com/buchenberg/yaah/commit/052aa44388948d8c4f765261091f23917c3d56ce))

## [0.79.4](https://github.com/buchenberg/yaah/compare/v0.79.3...v0.79.4) (2026-10-16)


### Bug Fixes

* **memory:** deletes that match nothing must not report success; full IDs everywhere ([9d4b549](https://github.com/buchenberg/yaah/commit/9d4b54990e2a03963512742e62eb3338b3374311)), closes [#328](https://github.com/buchenberg/yaah/issues/328)
* **memory:** stop truncating memory IDs; deletes that match nothing report not-found ([bf2a9b1](https://github.com/buchenberg/yaah/commit/bf2a9b1760e36ff5f2268e16e61e60cf499b8213))
* **tools:** stop truncating memory IDs to 12 chars ([b632c4e](https://github.com/buchenberg/yaah/commit/b632c4ecc55226c2cf9eea05dc59629e9a430c69))

## [0.79.3](https://github.com/buchenberg/yaah/compare/v0.79.2...v0.79.3) (2026-10-16)


### Bug Fixes

* **supervision:** address review — drift notes never pre-empt real errors, warnings channel for informational notes ([55162d6](https://github.com/buchenberg/yaah/commit/55162d6d9214e16d2fa01df7bf14b104472fb3da))
* **supervision:** address review — lossless-or-loud preservation, symlink-safe restores, empty dirs, quarantine denied creates ([7963a22](https://github.com/buchenberg/yaah/commit/7963a22df69f21a42c287c6c7699aee24c1ad0de))
* **supervision:** root workdir dispatches at their worktree; rewinds preserve uncaptured untracked files ([77893b2](https://github.com/buchenberg/yaah/commit/77893b2f9ad3be4e59cd76bb0aec38b6a20cb008))
* **supervision:** root workdir dispatches at their worktree; rewinds preserve uncaptured untracked files ([5c6c25a](https://github.com/buchenberg/yaah/commit/5c6c25a1d5b1cb3a9d1514cc85e18a53775c3304))

## [0.79.2](https://github.com/buchenberg/yaah/compare/v0.79.1...v0.79.2) (2026-10-15)


### Bug Fixes

* **memory,observability:** address review suggestions — limiter lock scope, test poll snapshots, counter test isolation ([224c652](https://github.com/buchenberg/yaah/commit/224c65231a57936a40dcdeb4d8ab1f8eef49e8c0))
* **observability:** mirror accumulated stream usage; normalize Anthropic cache accounting for gen_ai input tokens ([78bbcce](https://github.com/buchenberg/yaah/commit/78bbccef4f0e33b13528788bcfa18c0113decc71))

## [0.79.1](https://github.com/buchenberg/yaah/compare/v0.79.0...v0.79.1) (2026-10-15)


### Bug Fixes

* **agent:** keep sub-agents alive during silent LLM phases; preserve partial output on watchdog kill ([6819ec5](https://github.com/buchenberg/yaah/commit/6819ec545bd30b7807f7077f0259254e520c5023))
* **agent:** keep sub-agents alive during silent LLM phases; preserve partial output on watchdog kill ([fefcd19](https://github.com/buchenberg/yaah/commit/fefcd19dd764b2c8146e46346477b52567bdfbf9)), closes [#309](https://github.com/buchenberg/yaah/issues/309)
* **llm:** ticker heartbeats during silent waits (TTFT, blocking send, retry backoff) ([a332724](https://github.com/buchenberg/yaah/commit/a3327248bf67f947810bb280bcca464e4a6d9d6c))
* **tools,cli:** address review — embedding enablement condition in config show; sandbox write creates parent dirs ([daa8f14](https://github.com/buchenberg/yaah/commit/daa8f14645d5391f20da1831948beaf3bb608651))
* **tools,cli:** create parent dirs in atomic write; reject invalid calculate chars; show embedding config ([5e2a218](https://github.com/buchenberg/yaah/commit/5e2a218418e3a5de6bdab0b32eae8997efbea94a))
* **tools,cli:** create parent dirs in atomic write; reject invalid calculate chars; show embedding config ([ec342b6](https://github.com/buchenberg/yaah/commit/ec342b62ab7737356cd7fab38610522681e7072e))

## [0.79.0](https://github.com/buchenberg/yaah/compare/v0.78.2...v0.79.0) (2026-10-15)


### Features

* **providers:** adopt anthropic-sdk-go for the native Anthropic path ([a1ed879](https://github.com/buchenberg/yaah/commit/a1ed87929c48f4dc090a79f5812dcc3f61936e59))
* **providers:** adopt anthropic-sdk-go for the native Anthropic path ([0ba965b](https://github.com/buchenberg/yaah/commit/0ba965b5c9a9e4e5fb64ffd7af392095b3df160a))


### Bug Fixes

* **llm:** drain stream errors before synthesizing premature close ([65b066f](https://github.com/buchenberg/yaah/commit/65b066fd48730445b69abffc025d030177d4cc8c))
* **providers:** address Kilo re-review on the review-fix commit ([6611fda](https://github.com/buchenberg/yaah/commit/6611fda5362098634ba608274862f9674d2b9dab))
* **providers:** address review findings on the anthropic-sdk path ([8f3470a](https://github.com/buchenberg/yaah/commit/8f3470a7ef8165e15bb164da9c187bb47baaeb4d))

## [0.78.2](https://github.com/buchenberg/yaah/compare/v0.78.1...v0.78.2) (2026-10-13)


### Bug Fixes

* **review:** address PR [#303](https://github.com/buchenberg/yaah/issues/303) findings -- direct-construction docs, nil guard ([89b25d5](https://github.com/buchenberg/yaah/commit/89b25d5d8fb097e100529369d627755f0fd78c91))


### Code Refactoring

* **workspace:** swap the containerd sandbox backend to croft ([7cd6b11](https://github.com/buchenberg/yaah/commit/7cd6b11b62a08e0998e939955400c26959df2fa9))
* **workspace:** swap the containerd sandbox backend to croft ([a7a81d1](https://github.com/buchenberg/yaah/commit/a7a81d1609c20f3a554ecb959a10ed7130775a29))

## [0.78.1](https://github.com/buchenberg/yaah/compare/v0.78.0...v0.78.1) (2026-10-12)


### Documentation

* **bench:** per-task metrics in TB comparison; metrics extractor ([732cadd](https://github.com/buchenberg/yaah/commit/732caddd4ff58df682746636069ef82e470caa2f))
* **bench:** split TB results into RESULTS.md ([e4dd972](https://github.com/buchenberg/yaah/commit/e4dd9722a0d315f9fed259c7e8a02c3310e71f7d))
* **bench:** split TB results into RESULTS.md ([fad1595](https://github.com/buchenberg/yaah/commit/fad1595f1996f519c04974a0958465f5d4cb76d4))


### CI / Build

* **release:** assert tag_name non-empty; clarify fallback comment ([07ea34a](https://github.com/buchenberg/yaah/commit/07ea34a2c6034d9cdf0f59d7524ebd5e4f2e4731))
* **release:** stamp version/commit/date via ldflags ([4ea7e83](https://github.com/buchenberg/yaah/commit/4ea7e830b14a072d5e72b2c49df3132e0791a560))

## [0.78.0](https://github.com/buchenberg/yaah/compare/v0.77.0...v0.78.0) (2026-10-12)


### Features

* benchmark-driven improvements — one-shot non-interactivity, incremental usage flush, cache + sub-agent attribution ([335091a](https://github.com/buchenberg/yaah/commit/335091a7e908392e7c07e7fb845a06a133998c5e))
* benchmark-driven improvements — one-shot non-interactivity, usage flush, cache + sub-agent attribution ([dd038a7](https://github.com/buchenberg/yaah/commit/dd038a7d9c8e7b30d29f224b101ade2837518d7b))


### Bug Fixes

* benchmark improvements review fixes — cache-flow completeness, monotonic flush, serve-mode hooks ([0b58ea7](https://github.com/buchenberg/yaah/commit/0b58ea70a1f8df805c8fdb4f11a48399a30f9357))


### Documentation

* benchmark improvements — orphaned comment, CacheTokens precedence ([47d4186](https://github.com/buchenberg/yaah/commit/47d4186fd5822f75e682733df335b6b85b5c77e6))

## [0.77.0](https://github.com/buchenberg/yaah/compare/v0.76.0...v0.77.0) (2026-10-12)


### Features

* plan 07 phase H4 — retire the shared-global seam ([39cd251](https://github.com/buchenberg/yaah/commit/39cd2518bcb515feb9cbe53e71314e016c5ec02f))
* plan 07 phase H4 — retire the shared-global seam ([876235a](https://github.com/buchenberg/yaah/commit/876235aaa0f9f44488367723a3bf92c969d586ea))
* **runner:** plan 07 phase H6 -- post-halt dispatches refuse loudly ([bbee345](https://github.com/buchenberg/yaah/commit/bbee3457b5fc405f331eea579e07627e883fa29f))
* **runner:** plan 07 phase H6 — post-halt dispatches refuse loudly ([241ee5c](https://github.com/buchenberg/yaah/commit/241ee5c57fc2eedc81172180cc0a4c2cd0955b5e))


### Bug Fixes

* **runner:** H6 -- nil-root guard on the TOCTOU re-checks (review) ([ed0558e](https://github.com/buchenberg/yaah/commit/ed0558e055af0ace66beaf726f0c120f71d31b14))
* **runner:** H6 review -- close the halt TOCTOU on both fork paths; log capture in the test ([b99ba6e](https://github.com/buchenberg/yaah/commit/b99ba6ef3a29ad62d5538a87f166f52af2f595b7))


### Documentation

* agent-instructions review fixes ([e1052db](https://github.com/buchenberg/yaah/commit/e1052dbfcc585d6b71e1ec88e992afd1d3dc3e88))
* plan 07 shipped ([2fbbb82](https://github.com/buchenberg/yaah/commit/2fbbb82b787af868f7ec44f7711d7e7e1c0fee43))
* plan 07 shipped ([01eef09](https://github.com/buchenberg/yaah/commit/01eef09f6ac67cf30daab7b0c249719748419faf))
* plan 07 shipped — fix the PR count (review) ([506cd07](https://github.com/buchenberg/yaah/commit/506cd0723d4335c49415f779ba23471839c4899a))
* shepherd benchmark — complete the S7 redesign ([d1fa113](https://github.com/buchenberg/yaah/commit/d1fa113c27ffa251d03b9283000248247d679264))
* shepherd benchmark — Kilo review fixes ([c974998](https://github.com/buchenberg/yaah/commit/c974998e1d0d2f2c62706eec698083b6d478db37))
* shepherd benchmark — test prompts and an effectiveness harness ([16927ff](https://github.com/buchenberg/yaah/commit/16927ff54c5c75ed85de8594f05b591fac1e92b5))
* shepherd benchmark — test prompts and an effectiveness harness ([11e0706](https://github.com/buchenberg/yaah/commit/11e0706896cdc4dc92e7554f7d2e142818247c72))
* shepherd benchmark — verifier covers untracked files ([aad3acf](https://github.com/buchenberg/yaah/commit/aad3acf8a1586659716c8f10e32c21b0ca2f5917))
* shepherd benchmark review fixes ([41990c0](https://github.com/buchenberg/yaah/commit/41990c016e1c31464d1f031365dc014e438614d3))
* split the isolated-mode delta rows (Kilo review) ([8630741](https://github.com/buchenberg/yaah/commit/8630741d66a6883b15c6fa9ab5fe7bb1056ed55c))
* write up the agent instructions for the supervision surface ([b36d7cc](https://github.com/buchenberg/yaah/commit/b36d7cc158afd469be5119c988b830fbed38f417))
* write up the agent instructions for the supervision surface ([8ad3ad6](https://github.com/buchenberg/yaah/commit/8ad3ad6dd2fb8e3c2d4ea1edb4db19158c715cb1))

## [0.76.0](https://github.com/buchenberg/yaah/compare/v0.75.0...v0.76.0) (2026-10-12)


### Features

* **session:** plan 07 phase H2 -- close the shepherd infrastructure on a clean exit ([a57d5c1](https://github.com/buchenberg/yaah/commit/a57d5c1a2fcd1ec764104e5f1183cb465d50d7d3))
* **session:** plan 07 phase H2 — close the shepherd infrastructure on a clean exit ([2b19c9b](https://github.com/buchenberg/yaah/commit/2b19c9b75667b7d0eb45c5c998553a58b5e3373e))
* **shepherd:** plan 07 phases H3+H5 -- consume the typed partial settlement; log the recovery scan ([4fdbfec](https://github.com/buchenberg/yaah/commit/4fdbfec6f4c8071922bb873be696aa6236447c67))
* **shepherd:** plan 07 phases H3+H5 — typed partial settlement; recovery scan stats ([eea5a7f](https://github.com/buchenberg/yaah/commit/eea5a7f4835f877fdb2f8badd26da29b680d3f7a))


### Bug Fixes

* **session:** H2 -- drain warning reports the effective timeout (review) ([2ff4ff1](https://github.com/buchenberg/yaah/commit/2ff4ff10025c4b5e34c7143446eb8fda00ab52ab))
* **session:** H2 review -- session-owned drain seam, bus probe, global clear, silent idempotence ([9d21db0](https://github.com/buchenberg/yaah/commit/9d21db0cccdaf6f1392ec6e033fee17cdfb2df46))
* **shepherd:** H3+H5 review -- stage-aware ending, stats test, partial-settle test ([076a038](https://github.com/buchenberg/yaah/commit/076a038672f6662e6174dacc16fdc4b28b2cb7c4))


### Documentation

* H1 -- prune scoped to orphans; doctor described as a fresh scan (review) ([782e85b](https://github.com/buchenberg/yaah/commit/782e85b4a5c3700853e9e15bd3b83837d24345c5))
* plan 07 -- address review findings (three fallbacks, warn-only teardown, bus close, kernel stats) ([2ed124e](https://github.com/buchenberg/yaah/commit/2ed124e5534f2e529bba53e74be0116839d64623))
* plan 07 -- ErrRootTerminal cited at runner.go:719 (review) ([c95c541](https://github.com/buchenberg/yaah/commit/c95c54167c1e42ce1514d393320e5eb2564362df))
* plan 07 -- post-adoption hardening (architectural findings F1-F7) ([5529e5d](https://github.com/buchenberg/yaah/commit/5529e5d197ef54cd0fe8349fd1a6e694509ab471))
* plan 07 — post-adoption hardening (F1–F7) ([b0bfe6b](https://github.com/buchenberg/yaah/commit/b0bfe6b38d0d436019203b83746dd5f217da961d))
* plan 07 phase H1 -- freeze the adoption audit; document the supervision lifecycle ([974a2c8](https://github.com/buchenberg/yaah/commit/974a2c88fa7a7158b291cd5a3dcb204a1f91aae7))
* plan 07 phase H1 — freeze the adoption audit; document the supervision lifecycle ([2a0b43e](https://github.com/buchenberg/yaah/commit/2a0b43ed9feb84b2bd34f4224c45f2b2ec60a303))


### Tests

* **recovery:** H5 -- no positive-duration assert on a sub-tick scan (windows ci) ([43687d5](https://github.com/buchenberg/yaah/commit/43687d577e7f583d03db74718bb44adb2d101222))
* **session:** H2 survivor test closes the store before TempDir cleanup (windows ci) ([2dcf9ac](https://github.com/buchenberg/yaah/commit/2dcf9ac5d1a867124dda49c511d6b3cc9ccf228e))
* **session:** H3 -- privileged-runner guard on the teardown-failure injection (review) ([9358d0e](https://github.com/buchenberg/yaah/commit/9358d0edc80e7b90b45ae7a8400fed83e58d382a))
* **session:** H3 -- probe written before the read-only chmod (review follow-up) ([99f97e6](https://github.com/buchenberg/yaah/commit/99f97e6f5adee4ba90d5e51b780fca5ccec5ad4b))

## [0.75.0](https://github.com/buchenberg/yaah/compare/v0.74.0...v0.75.0) (2026-10-11)


### Features

* **shepherd:** plan 06 phase D -- re-pin kernel v0.14.0, retire the worktree record ([a21798f](https://github.com/buchenberg/yaah/commit/a21798faa6b6564346ce0c49fac1750de2b5519d))
* **shepherd:** plan 06 phase D — re-pin kernel v0.14.0, retire the worktree record ([25656a0](https://github.com/buchenberg/yaah/commit/25656a0fcf086b21635d5ade55704f4abd28ef1c))


### Bug Fixes

* **recovery:** trusted repo, not the occupant's; genuine legacy-fallback coverage (review) ([a2d38d6](https://github.com/buchenberg/yaah/commit/a2d38d67a8b268789390ea46aaa91b53471cc800))

## [0.74.0](https://github.com/buchenberg/yaah/compare/v0.73.0...v0.74.0) (2026-10-11)


### Features

* **shepherd:** R3 —  list +  verb ([82bd5b4](https://github.com/buchenberg/yaah/commit/82bd5b46120aef939e6a902bb6fe0c51932a7eb3))


### Bug Fixes

* **shepherd:** R3 -- plain-quoted prune hint ([f02bb51](https://github.com/buchenberg/yaah/commit/f02bb5191d8656c593d8bd754589c20f8221d789))
* **shepherd:** R3 -- symlink-aware worktree ownership check ([2109f50](https://github.com/buchenberg/yaah/commit/2109f50aca6b33a959763d9b332a884c82337641))
* **shepherd:** R3 review round 1 -- ownership verification before deletion ([c3cf354](https://github.com/buchenberg/yaah/commit/c3cf354df5de67cc635f14600aa78204ac34fd9a))

## [0.73.0](https://github.com/buchenberg/yaah/compare/v0.72.0...v0.73.0) (2026-10-11)


### Features

* **shepherd:** R2 -- resume reattach, PruneTerminal on close, doctor check ([d0a8ab9](https://github.com/buchenberg/yaah/commit/d0a8ab97c30c6f48eca20617424e686bb08b3bd5))
* **shepherd:** R2 — resume reattach, PruneTerminal on close, doctor check ([d2a5241](https://github.com/buchenberg/yaah/commit/d2a5241b506f8ef6591455809f41b4d370b4161a))


### Bug Fixes

* **shepherd:** R2 -- restore CreateRootScope's doc comment ([b7bc668](https://github.com/buchenberg/yaah/commit/b7bc6681f13fdd71e7871c4881184d61a8f00d6c))
* **shepherd:** R2 review round 1 -- doctor auto-heal parity, explicit degraded mode, prune after drain ([abdf0eb](https://github.com/buchenberg/yaah/commit/abdf0eba71818c8e15a35004bb5f3ab9c870e9d9))

## [0.72.0](https://github.com/buchenberg/yaah/compare/v0.71.0...v0.72.0) (2026-10-11)


### Features

* **shepherd:** R1 -- RecoverScopes at startup with warn-only orphans ([cfb17e1](https://github.com/buchenberg/yaah/commit/cfb17e106e0455e1e9c5c2d3e771a07c692d2846))
* **shepherd:** R1 — RecoverScopes at startup, warn-only orphans ([870a7c2](https://github.com/buchenberg/yaah/commit/870a7c2d8429b84d9e8248bb2e2083f8f6eb51ea))


### Bug Fixes

* **shepherd:** R1 -- delivery-assertion race in the call-cancellation jobs test ([69f6ef7](https://github.com/buchenberg/yaah/commit/69f6ef7fc325d0182f0704340bf9527053dbd61e))
* **shepherd:** R1 -- same-file worktree matching; usage-attribution test race ([5b0a722](https://github.com/buchenberg/yaah/commit/5b0a7225a50f345415eb6c162c8528a2403fe15d))
* **shepherd:** R1 -- settle the last two jobs-test completion races ([c3921a9](https://github.com/buchenberg/yaah/commit/c3921a98b552fe96774bcd085854750c7bc00550))
* **shepherd:** R1 review round 1 -- strict adoption, inert orphans, loud disable ([4b769f2](https://github.com/buchenberg/yaah/commit/4b769f2d6d38019d790270fcfcc57c6198259d25))
* **shepherd:** R1 review round 2 -- root-mode gate, unadopted bucket, teardown guard ([469a3d2](https://github.com/buchenberg/yaah/commit/469a3d2d4a2771e554de7332c9f5eba8c8b17a10))

## [0.71.0](https://github.com/buchenberg/yaah/compare/v0.70.0...v0.71.0) (2026-10-11)


### Features

* **shepherd:** C2 -- fork/choose via Seal/Settle ([1780c67](https://github.com/buchenberg/yaah/commit/1780c6771d2a5908448a436ee3d95ba2d75808b9))
* **shepherd:** C2 — fork/choose via Seal/Settle (local mode) ([355e9cb](https://github.com/buchenberg/yaah/commit/355e9cb7eb9c692f00205514198ef3d2c371e4ee))


### Bug Fixes

* **shepherd:** C1 review follow-ups — denial completeness and cumulative rollback ([88902b0](https://github.com/buchenberg/yaah/commit/88902b0a6cc39552c7b3226942a5492a93ec4244))
* **shepherd:** C2 -- dirty-fork choose test tolerates Windows capture drift ([b4a3da2](https://github.com/buchenberg/yaah/commit/b4a3da2513df75a87f62501f773ff068d0dff252))
* **shepherd:** C2 -- drop the dirty-fork settle test; document the kernel gap ([0e62d09](https://github.com/buchenberg/yaah/commit/0e62d09e7527610be4b390dfcacb754919987cae))
* **shepherd:** C2 review round 1 -- settlement ordering, baseline parity, digests ([fc70493](https://github.com/buchenberg/yaah/commit/fc70493a392d3d77cc14aa5d958989435a20adbc))
* **shepherd:** C2 review round 2 -- cancel-free recovery, Windows dirty-fork pin ([e01d53a](https://github.com/buchenberg/yaah/commit/e01d53a40477b403e8d1e48efea186d5e5fa9118))

## [0.70.0](https://github.com/buchenberg/yaah/compare/v0.69.0...v0.70.0) (2026-10-11)


### Features

* **shepherd:** C1 -- accept via CommitMerge ([1cca81c](https://github.com/buchenberg/yaah/commit/1cca81cac7131862209130f4ea9a410f70e2b1b8))
* **shepherd:** C1 — accept via CommitMerge (local mode) ([f9493c0](https://github.com/buchenberg/yaah/commit/f9493c0e1bf311d5eec82d17a670534f98713c63))

## [0.69.0](https://github.com/buchenberg/yaah/compare/v0.68.0...v0.69.0) (2026-10-11)


### Features

* **shepherd:** B4 — supervisor status lists rule firings ([3f88b8d](https://github.com/buchenberg/yaah/commit/3f88b8d941a923f47590a5a760fa23b03d649e3c))

## [0.68.0](https://github.com/buchenberg/yaah/compare/v0.67.0...v0.68.0) (2026-10-11)


### Features

* **shepherd:** B3 -- intervention dispatch end-to-end ([2092ca9](https://github.com/buchenberg/yaah/commit/2092ca914f8bac50ac9c324878ffa05f57410396))
* **shepherd:** B3 — intervention dispatch end-to-end ([814084d](https://github.com/buchenberg/yaah/commit/814084d0681011b1936e711e2af05cf5db909c5d))


### Bug Fixes

* **shepherd:** B3 review round 1 -- halt safety, event-named guidance, race-free tests ([6ddc140](https://github.com/buchenberg/yaah/commit/6ddc1406d7d010831dcaefc2d45bd9358c3fd26b))

## [0.67.0](https://github.com/buchenberg/yaah/compare/v0.66.0...v0.67.0) (2026-10-11)


### Features

* **shepherd:** B2 — the blocking destructive guard at sub-agent dispatch ([50d86b8](https://github.com/buchenberg/yaah/commit/50d86b8ea49b9df4171997e90c66a88013230108))


### Bug Fixes

* **shepherd:** B2 review round 1 -- fail closed, background_process, doc fix ([31f5a68](https://github.com/buchenberg/yaah/commit/31f5a685787e4122f63f3d1808f282d47477c0a6))
* **shepherd:** B2 review round 2 -- empty payload fails closed, read-only process actions pass ([105d1f9](https://github.com/buchenberg/yaah/commit/105d1f96c60f53014edaa668bdc9e88afe1ae50d))

## [0.66.0](https://github.com/buchenberg/yaah/compare/v0.65.1...v0.66.0) (2026-10-11)


### Features

* **shepherd:** B1 -- the advisory rules engine, bridged to execution ([316ea63](https://github.com/buchenberg/yaah/commit/316ea6308130882ce35279db3a3086f5a4b97995))
* **shepherd:** B1 — the advisory rules engine, bridged to execution ([a54ae10](https://github.com/buchenberg/yaah/commit/a54ae10e701a50a832194012b7282802f2289cbe))


### Bug Fixes

* **config:** B1 review round 2 -- supervisor validation follows the stanza's contract ([0d7e423](https://github.com/buchenberg/yaah/commit/0d7e423c95950b33df54dcab90ac17d63cb9c495))
* **shepherd:** B1 review round 1 -- lifecycle, precedence, validation, windows ([f9edda2](https://github.com/buchenberg/yaah/commit/f9edda20d4af05390e21bb7b32134b47819ebbba))

## [0.65.1](https://github.com/buchenberg/yaah/compare/v0.65.0...v0.65.1) (2026-10-11)


### Bug Fixes

* **config:** review round 3 -- refuse an empty fifo_dir with the cause named ([cbc22b4](https://github.com/buchenberg/yaah/commit/cbc22b48f96d0c27efe85f90ea7b1ca5d2a057cd))
* **config:** review round 4 -- host-absolute fifo paths in tests ([3c85129](https://github.com/buchenberg/yaah/commit/3c851296780d7fbf434f2e758702f7265d7d64e4))
* **config:** review round 5 -- absolutize the test fifo paths ([dc0271e](https://github.com/buchenberg/yaah/commit/dc0271e02bc554f14715bc5c8ff2d57515f98cab))
* **jobs:** wait for delivery, not just terminal status, in RunnerError test ([fe5d5d1](https://github.com/buchenberg/yaah/commit/fe5d5d175ce6515e368e7ffa12139ed89801429c))
* **workspace:** review round 2 -- home fallback guard and Image passthrough ([27f10f1](https://github.com/buchenberg/yaah/commit/27f10f1a893436a7dff678720bd409392874bd2d))
* **workspace:** review round 2 -- home fallback guard and Image passthrough ([6c2ee3c](https://github.com/buchenberg/yaah/commit/6c2ee3c6e3e6c81209b9a6dedb0f7a6881fa9f0b))

## [0.65.0](https://github.com/buchenberg/yaah/compare/v0.64.0...v0.65.0) (2026-10-11)


### Features

* **workspace:** run isolated sessions unprivileged (fifo_dir + adapter v0.2.1) ([67e741d](https://github.com/buchenberg/yaah/commit/67e741d42ff60cd0a8ee753efa915abb6efaf7fe))
* **workspace:** run isolated sessions unprivileged (fifo_dir + adapter v0.2.1) ([5d260bb](https://github.com/buchenberg/yaah/commit/5d260bb61e0a4fc3664cabe1cf9262e05eae6233))


### Bug Fixes

* **config:** pass a configured fifo_dir through as-is ([84a37d9](https://github.com/buchenberg/yaah/commit/84a37d97b8e4c74c11e65af64c4bccff803f6f45))
* **workspace:** review round 1 -- private fifo default, passthrough test, doc accuracy ([56f0b0c](https://github.com/buchenberg/yaah/commit/56f0b0c82a9ef357eceebc8f3ffdfd0465313eac))

## [0.64.0](https://github.com/buchenberg/yaah/compare/v0.63.0...v0.64.0) (2026-10-11)


### Features

* **shepherd:** A1 -- session root scope; sub-agent scopes fork it ([0823458](https://github.com/buchenberg/yaah/commit/08234587b817d8e19244a40b5bd4ddac1fc03f79))
* **shepherd:** A1 -- session root scope; sub-agent scopes fork it ([1638347](https://github.com/buchenberg/yaah/commit/1638347db0376bc46187bc816e4b0a71826905fb))
* **shepherd:** A2 -- the inject bridge: supervisor guidance reaches running loops ([17604ae](https://github.com/buchenberg/yaah/commit/17604aee1f930df4cfe96ed33166eb2ac9666c07))
* **shepherd:** A2 -- the inject bridge: supervisor guidance reaches running loops ([672e328](https://github.com/buchenberg/yaah/commit/672e328b9e9155d8b29edb23f3d3e82773ba8a4c))
* **shepherd:** A3 -- the halt bridge: supervisor halt cancels running loops ([472c93f](https://github.com/buchenberg/yaah/commit/472c93f18614cd8f0fc294e2697dd240899dfe02))
* **shepherd:** A3 -- the halt bridge: supervisor halt cancels running loops ([b415fa1](https://github.com/buchenberg/yaah/commit/b415fa193e64ad273fd62be215886a074c5a7c38))


### Bug Fixes

* **shepherd:** A1 review round 1 -- root halt guard, capture probe, empty-repo guard ([227150d](https://github.com/buchenberg/yaah/commit/227150d7c026a20ddf740efbe3ce2b94e1bc03bd))
* **shepherd:** A2 review round 1 -- session-owned registry, honest outcomes, tight cut ([f340957](https://github.com/buchenberg/yaah/commit/f34095741ce4a49b5660be95a11641829f19b322))
* **shepherd:** A3 review round 1 -- halt waits for the run to quiesce before teardown ([eea5d36](https://github.com/buchenberg/yaah/commit/eea5d36b8db49171d739305791ffcf1e4950d97a))


### Documentation

* **plan:** review round 1 -- step IDs, config location, defaults, exit wording ([db80172](https://github.com/buchenberg/yaah/commit/db80172a72bc8dedc3b1641b4c1ef689cb906758))
* **plan:** shepherd kernel adoption -- audit, decisions, phased execution ([9fd6796](https://github.com/buchenberg/yaah/commit/9fd6796e3f8e00e90bb7acb5a2a5b5fb8784dd56))
* **plan:** shepherd kernel adoption -- audit, decisions, phased execution ([590abca](https://github.com/buchenberg/yaah/commit/590abca1ea500c4d0a888e85aac4ec5839d1dd6e))
* review round 1 -- active docs follow the sandbox component move ([376cf87](https://github.com/buchenberg/yaah/commit/376cf87f8f6eb06f2a2a7e13611e8793bcd02ce7))

## [0.63.0](https://github.com/buchenberg/yaah/compare/v0.62.0...v0.63.0) (2026-10-11)


### Features

* **workspace:** step 9 -- sub-agent sandbox inheritance (D2), test matrix, docs ([2f673ee](https://github.com/buchenberg/yaah/commit/2f673eecc2a585b2971079da8862e44a7fa1fa2c))


### Bug Fixes

* **test:** make the local-route workdir assertion platform-portable ([6c24735](https://github.com/buchenberg/yaah/commit/6c24735b1eddf96ccb5492ac3f4f5710e599d3c6))
* **workspace:** review round 1 -- gate ordering, env header, spill, prompt wording ([2392c26](https://github.com/buchenberg/yaah/commit/2392c2654475cf0dc6b20538cc20e68c6fec38e0))
* **workspace:** review round 2 -- shell guidance agrees with the header, single spill predicate, honest test ([d6a6a2d](https://github.com/buchenberg/yaah/commit/d6a6a2da4a2a0239641e696859afd8b5347c2375))

## [0.62.0](https://github.com/buchenberg/yaah/compare/v0.61.0...v0.62.0) (2026-10-11)


### Features

* **doctor:** step-8 activation visibility -- workspace check + live E2E harness (plan §2.4) ([9aac5fb](https://github.com/buchenberg/yaah/commit/9aac5fb639dd19950b0528c2fc61904e449eb4a5))
* **doctor:** step-8 activation visibility -- workspace check + live E2E harness (plan §2.4) ([fc10c7b](https://github.com/buchenberg/yaah/commit/fc10c7b0570906950bdfa47acc8e053f4be48bea))


### Bug Fixes

* **workspace:** rg prints no filename for a single-file search ([ab16c61](https://github.com/buchenberg/yaah/commit/ab16c611a7eb8277170abec2fd06921948c65575))
* **workspace:** second review round -- the chunk bound respects MAX_ARG_STRLEN ([cd97ad3](https://github.com/buchenberg/yaah/commit/cd97ad390974f9fcfd9c93dc18312ae669df8f5b))
* **workspace:** step-8 review findings -- doctor validates the stanza, the live harness dispatches through the registry ([6510463](https://github.com/buchenberg/yaah/commit/6510463fb164abd07b9735944037ae342749ec4f))
* **workspace:** the sandbox write must carry content in argv, not stdin ([6addeec](https://github.com/buchenberg/yaah/commit/6addeec543631e56293a06d1ba08d081e0cea77c))


### Documentation

* **plan:** step 8's live verdict is recorded -- MET, end to end ([3f3bf48](https://github.com/buchenberg/yaah/commit/3f3bf481b65fc8cdda1785935cbb0ffc2551990c))
* **plan:** the live verdict stands on the strengthened harness ([3b29f95](https://github.com/buchenberg/yaah/commit/3b29f95c0f251d475e2a53f958b2ea15204d3167))
* podman save refuses to overwrite an existing tarball ([b2e9a4c](https://github.com/buchenberg/yaah/commit/b2e9a4c6bd07560435f59c5c4922a1c0fb386655))
* runbook for the live isolated-workspace activation test ([4e72d16](https://github.com/buchenberg/yaah/commit/4e72d169e52a82faf9fee87c0bb0b95baf2c4cfc))
* the D5 image needs go on the default PATH, not the image ENV ([2f927e5](https://github.com/buchenberg/yaah/commit/2f927e548aaa26271930f14321cc119d62332cf8))
* the live runbook's run section is one copy-paste block ([f1ce647](https://github.com/buchenberg/yaah/commit/f1ce6473e02687e4b9bcfab6cc3e02b6b82df886))
* the live-test image import needs containerd's -n namespace ([c2c423b](https://github.com/buchenberg/yaah/commit/c2c423bd080be6b547c0a6df81d1c9b69e74ef92))
* the live-test image must be unpacked, not just imported ([08a0708](https://github.com/buchenberg/yaah/commit/08a0708e4beb0cd3d1e7595e5ce6ff0054999683))
* **workspace:** the live harness needs sudo env, not sudo -E ([a02307a](https://github.com/buchenberg/yaah/commit/a02307a28cca9b14ba47402557d83fb6d8b694de))

## [0.61.0](https://github.com/buchenberg/yaah/compare/v0.60.0...v0.61.0) (2026-10-11)


### Features

* **workspace:** the step-7 tool surface -- curated registry, apply_out, prompt delta, D4 record ([85ad98f](https://github.com/buchenberg/yaah/commit/85ad98f91a80b3cd40abe5b445b4376792dfecd0))
* **workspace:** the step-7 tool surface -- curated registry, apply_out, prompt delta, D4 record (step 7, plan §2.1/§2.2/§3) ([b89eada](https://github.com/buchenberg/yaah/commit/b89eadaf424a780f1483f006667e25979be49372))


### Bug Fixes

* **workspace:** close the step-7 review findings -- host-mutation paths, honest apply-out approval ([79960dd](https://github.com/buchenberg/yaah/commit/79960ddbd66034bf575080c35e9e10693d974c62))

## [0.60.0](https://github.com/buchenberg/yaah/compare/v0.59.2...v0.60.0) (2026-10-11)


### Features

* **workspace:** the D1 bootstrap -- copy-in, baseline capture, apply-out (step 6, plan §2.3) ([d2a8793](https://github.com/buchenberg/yaah/commit/d2a879331e63ce1a4817be3f1110bced49f45262))


### Bug Fixes

* **workspace:** harden the D1 bootstrap -- CI failures and PR review findings ([a2ef845](https://github.com/buchenberg/yaah/commit/a2ef8453357079f889fc75907469fa6d38176b7c))

## [0.59.2](https://github.com/buchenberg/yaah/compare/v0.59.1...v0.59.2) (2026-10-11)


### Bug Fixes

* **workspace:** bound the failed-start sandbox teardown -- the third destroy site ([988fc2a](https://github.com/buchenberg/yaah/commit/988fc2a90401d89ec0728589b2caf1def9ada3de))
* **workspace:** bound the failed-start sandbox teardown -- the third destroy site ([481e7d0](https://github.com/buchenberg/yaah/commit/481e7d095a2dd35f2a002ac5f2d53f4c6a93d070))

## [0.59.1](https://github.com/buchenberg/yaah/compare/v0.59.0...v0.59.1) (2026-10-11)


### Bug Fixes

* **llm:** address the PR [#235](https://github.com/buchenberg/yaah/issues/235) review -- overflow-first 400 ordering, the promised table cases, loud drop, honest comment ([7021f46](https://github.com/buchenberg/yaah/commit/7021f46e64816684d80320039c04585e9f4aeaf6))
* **llm:** drop response_format and replay when a provider rejects it ([8c414ee](https://github.com/buchenberg/yaah/commit/8c414ee9a10c619e0c494ecd42e6d5dbf1104066))
* **llm:** the drop warning carries the provider's error, not the canned label ([4b0c43e](https://github.com/buchenberg/yaah/commit/4b0c43ef54a10eda1babdd0fefdf0c0f84293cf9))

## [0.59.0](https://github.com/buchenberg/yaah/compare/v0.58.0...v0.59.0) (2026-10-11)


### Features

* **workspace:** sandbox construction + lifecycle -- step 5 (plan §1.2) ([5ae4a32](https://github.com/buchenberg/yaah/commit/5ae4a3290aec076d2496cfd6f72fcc9b2c9aec12))


### Bug Fixes

* **workspace:** address the PR [#233](https://github.com/buchenberg/yaah/issues/233) re-review -- followup-channel ordering, backfill vs the startup guard ([3e62093](https://github.com/buchenberg/yaah/commit/3e620932d49ed482d2233c3a9120711ee56e8079))
* **workspace:** address the PR [#233](https://github.com/buchenberg/yaah/issues/233) review -- probe leaks, teardown races, startup resource ownership ([05dbd8a](https://github.com/buchenberg/yaah/commit/05dbd8a9cb839d1989f4f0fec8c4712dfd38d9ef))

## [0.58.0](https://github.com/buchenberg/yaah/compare/v0.57.0...v0.58.0) (2026-10-11)


### Features

* **workspace:** the workspace.backend config surface — step 4 (plan §1.1 + D5) ([380cd59](https://github.com/buchenberg/yaah/commit/380cd5918778b45e889bdc6daf12ac8bbf94fb67))


### Bug Fixes

* **config:** the workspace root is a POSIX path, not a host path ([58d429d](https://github.com/buchenberg/yaah/commit/58d429ddbf693b3fcaf27c0dd335fd4d2e05c2f5))
* **workspace:** address the PR [#231](https://github.com/buchenberg/yaah/issues/231) review -- POSIX roots cleaned, probe teardown surfaced, toolchain floor honest ([b156610](https://github.com/buchenberg/yaah/commit/b156610f05baf8c80769fa01215eca88bd7c74da))

## [0.57.0](https://github.com/buchenberg/yaah/compare/v0.56.3...v0.57.0) (2026-10-10)


### Features

* **kernel:** pin shepherd-kernel-go v0.10.0 -- ctx-first store sweep (step 3c) ([774739d](https://github.com/buchenberg/yaah/commit/774739dabb4f636616a38e5a0d2f7e1156733550))
* **kernel:** pin shepherd-kernel-go v0.10.0 — ctx-first store sweep (step 3c) ([c8d691e](https://github.com/buchenberg/yaah/commit/c8d691eafd23494ae0349fa25ed7192522b63c03))


### Bug Fixes

* **kernel:** address the PR [#229](https://github.com/buchenberg/yaah/issues/229) review -- the cancel-free rule, applied consistently ([4300ff3](https://github.com/buchenberg/yaah/commit/4300ff3ef362f9f403d5013c4964409ad61a600b))

## [0.56.3](https://github.com/buchenberg/yaah/compare/v0.56.2...v0.56.3) (2026-10-10)


### Documentation

* fresh frameworks comparison (2026-10-07) + README positioning section ([eee5819](https://github.com/buchenberg/yaah/commit/eee5819fb7ea947e7e866a4524a104619f3e42ca))

## [0.56.2](https://github.com/buchenberg/yaah/compare/v0.56.1...v0.56.2) (2026-10-10)


### Documentation

* **plans:** refresh the isolated-workspace plan against kernel v0.4.1→v0.10.0 ([a0455c1](https://github.com/buchenberg/yaah/commit/a0455c12b09a1ce42a84ec1f0a7d565d3a24dffb))
* **plans:** refresh the isolated-workspace plan against kernel v0.4.1→v0.10.0 ([01baeca](https://github.com/buchenberg/yaah/commit/01baeca70aeca6aa542e6d5182692c44caf038f4))

## [0.56.1](https://github.com/buchenberg/yaah/compare/v0.56.0...v0.56.1) (2026-10-07)


### Documentation

* markdown accuracy audit — fix stale commands, broken links, drift ([#223](https://github.com/buchenberg/yaah/issues/223)) ([4553485](https://github.com/buchenberg/yaah/commit/45534854b869c9a4d0b0889a057d942cf8f57a9c))

## [0.56.0](https://github.com/buchenberg/yaah/compare/v0.55.2...v0.56.0) (2026-10-07)


### Features

* **subagent:** give sub-agents a lean base prompt ([#221](https://github.com/buchenberg/yaah/issues/221)) ([4203df7](https://github.com/buchenberg/yaah/commit/4203df7b8e41073e31f64a72e3313cde35de5c32))

## [0.55.2](https://github.com/buchenberg/yaah/compare/v0.55.1...v0.55.2) (2026-10-07)


### Bug Fixes

* **tools:** add Workspace.Lstat and stop embedding sandbox exec output in errors ([#216](https://github.com/buchenberg/yaah/issues/216)) ([22f913f](https://github.com/buchenberg/yaah/commit/22f913fdd4103afb55b773ddc9d25c6f2a081537))


### Documentation

* **plans:** advance the isolated-workspace plan to step 4 ([#219](https://github.com/buchenberg/yaah/issues/219)) ([4c1e099](https://github.com/buchenberg/yaah/commit/4c1e099e9f057a60086de27c90eff76968775914))

## [0.55.1](https://github.com/buchenberg/yaah/compare/v0.55.0...v0.55.1) (2026-09-01)


### Features

* Add sub-agent turn budget floors (min_turns / min_iterations) ([#213](https://github.com/buchenberg/yaah/issues/213)) ([d446099](https://github.com/buchenberg/yaah/commit/d446099edc0c6b4bf984b3abb0281686e3ab531a))

## [0.55.0](https://github.com/buchenberg/yaah/compare/v0.54.0...v0.55.0) (2026-08-23)


### Features

* **persistence:** cross-link sessions, OTel traces, and Shepherd fac… ([#201](https://github.com/buchenberg/yaah/issues/201)) ([c18263c](https://github.com/buchenberg/yaah/commit/c18263c2f477422898feb65064d1d5c2821e10ab))

## [0.54.0](https://github.com/buchenberg/yaah/compare/v0.53.0...v0.54.0) (2026-08-20)


### Features

* harden SQLite persistence ([#198](https://github.com/buchenberg/yaah/issues/198)) ([fff8aca](https://github.com/buchenberg/yaah/commit/fff8aca96ec9e280b35f54a16553fcc57a9532b3))

## [0.53.0](https://github.com/buchenberg/yaah/compare/v0.52.1...v0.53.0) (2026-08-10)


### Features

* add SupervisorTool for sub-agent supervision ([7f4bcd4](https://github.com/buchenberg/yaah/commit/7f4bcd444e3ecd4ec0434cae006f8e934f731961))

## [0.52.1](https://github.com/buchenberg/yaah/compare/v0.52.0...v0.52.1) (2026-08-09)


### Bug Fixes

* ACP bugs [#179](https://github.com/buchenberg/yaah/issues/179)-[#182](https://github.com/buchenberg/yaah/issues/182), add semantic skill search, update prompt descriptions ([#189](https://github.com/buchenberg/yaah/issues/189)) ([de501d9](https://github.com/buchenberg/yaah/commit/de501d94b8a92d10da2253660ee8f514bfef6910))

## [0.52.0](https://github.com/buchenberg/yaah/compare/v0.51.2...v0.52.0) (2026-08-07)


### Features

* extract tviewmd markdown renderer and wire into tui2 ([#183](https://github.com/buchenberg/yaah/issues/183)) ([563b032](https://github.com/buchenberg/yaah/commit/563b03298aee467f1efad2c0c20ad00b5ff86607))

## [0.51.2](https://github.com/buchenberg/yaah/compare/v0.51.1...v0.51.2) (2026-08-07)


### Code Refactoring

* break tools→agent/subagent cycle, extract control types, unify compaction ([#176](https://github.com/buchenberg/yaah/issues/176)) ([bdd9122](https://github.com/buchenberg/yaah/commit/bdd9122f90395bad98295f4c2c30be189c5e006b))

## [0.51.1](https://github.com/buchenberg/yaah/compare/v0.51.0...v0.51.1) (2026-08-07)


### Code Refactoring

* architectural hardening — slog, sentinel errors, prompts init ([#171](https://github.com/buchenberg/yaah/issues/171)) ([a261b38](https://github.com/buchenberg/yaah/commit/a261b385e35c59d966c7188a308f6f6d5a7e26f8))

## [0.51.0](https://github.com/buchenberg/yaah/compare/v0.50.0...v0.51.0) (2026-08-06)


### Features

* **mcp:** load servers from config.yaml, add headers, remove legacy manifests ([#164](https://github.com/buchenberg/yaah/issues/164)) ([1d84e92](https://github.com/buchenberg/yaah/commit/1d84e92129e9235829e5f3111f8388565ab12129))
* **tools:** workspace containment with ask fallback ([#163](https://github.com/buchenberg/yaah/issues/163)) ([b8f991a](https://github.com/buchenberg/yaah/commit/b8f991ab3043b16c1cafea263e090c59d20f6bd7))


### Bug Fixes

* **tui:** always show tool results collapsed when verbose is off ([#166](https://github.com/buchenberg/yaah/issues/166)) ([76e078d](https://github.com/buchenberg/yaah/commit/76e078d38976007ab2bf66400b68f4a83598d4aa))
* **tui:** register mouse zones for tools even when verbose is off ([#167](https://github.com/buchenberg/yaah/issues/167)) ([aa570f7](https://github.com/buchenberg/yaah/commit/aa570f783adecaa95a92c56ced776c804ebe53f6))
* update deepseek-v4 context window to 1M tokens ([#165](https://github.com/buchenberg/yaah/issues/165)) ([f03df31](https://github.com/buchenberg/yaah/commit/f03df315089ecf7e4a2def97bdd079334a676a1a))


### Tests

* add coverage for banner, observability, process, toolfmt ([#168](https://github.com/buchenberg/yaah/issues/168)) ([ec9f8a9](https://github.com/buchenberg/yaah/commit/ec9f8a9042d7f2225f17659f8052be7be58d09c6))

## [0.50.0](https://github.com/buchenberg/yaah/compare/v0.49.0...v0.50.0) (2026-08-06)


### Features

* **tui2:** separate task pane, move provider info to InfoPane ([#160](https://github.com/buchenberg/yaah/issues/160)) ([f28736b](https://github.com/buchenberg/yaah/commit/f28736b992d6782e1ecf935796ee328955b7fc12))
* **web:** colon-commands, reasoning toggle, search, UX polish ([#162](https://github.com/buchenberg/yaah/issues/162)) ([abcea76](https://github.com/buchenberg/yaah/commit/abcea76c90d03b078ba9103e402ac46c08eeeea8))

## [0.49.0](https://github.com/buchenberg/yaah/compare/v0.48.1...v0.49.0) (2026-08-06)


### Features

* TUI MCP bridge and quiet mode ([#159](https://github.com/buchenberg/yaah/issues/159)) ([c56af0c](https://github.com/buchenberg/yaah/commit/c56af0c87f4608bb6be5c706f49ec002f858d45e))


### Code Refactoring

* **agent:** extract event types into events/ sub-package ([#157](https://github.com/buchenberg/yaah/issues/157)) ([8f47ce6](https://github.com/buchenberg/yaah/commit/8f47ce6d9cd8fb549446e3a43f791c50f9d9fa5c))

## [0.48.1](https://github.com/buchenberg/yaah/compare/v0.48.0...v0.48.1) (2026-08-05)


### Code Refactoring

* **tools:** split task.go into focused files ([#155](https://github.com/buchenberg/yaah/issues/155)) ([07ea13d](https://github.com/buchenberg/yaah/commit/07ea13d8f5bbbe3cf1031ef8fd7a608dcd401865))

## [0.48.0](https://github.com/buchenberg/yaah/compare/v0.47.3...v0.48.0) (2026-08-05)


### Features

* **tui:** single-line role-colored sub-agents with result expand toggle ([#153](https://github.com/buchenberg/yaah/issues/153)) ([1f5a9ff](https://github.com/buchenberg/yaah/commit/1f5a9ff4d5de71dd7fce03a0ffe3246a597cc0f7))


### Code Refactoring

* **tui:** break up tui.go god file into focused files ([#152](https://github.com/buchenberg/yaah/issues/152)) ([1e04f6c](https://github.com/buchenberg/yaah/commit/1e04f6c0c99acf4a22cf45eea10240125afbae1b))

## [0.47.3](https://github.com/buchenberg/yaah/compare/v0.47.2...v0.47.3) (2026-08-05)


### Code Refactoring

* break up agent_frame.go into focused files ([#149](https://github.com/buchenberg/yaah/issues/149)) ([d9c68e8](https://github.com/buchenberg/yaah/commit/d9c68e80a016fd02c1ae4b9f2579c29ace39deca))

## [0.47.2](https://github.com/buchenberg/yaah/compare/v0.47.1...v0.47.2) (2026-08-05)


### Code Refactoring

* extract LLM compaction from Loop into ContextManager ([#147](https://github.com/buchenberg/yaah/issues/147)) ([e43f55b](https://github.com/buchenberg/yaah/commit/e43f55b0522a8fb194af84780d4b218295370608))

## [0.47.1](https://github.com/buchenberg/yaah/compare/v0.47.0...v0.47.1) (2026-08-05)


### Bug Fixes

* compaction effectiveness, OTel wiring, and context % accuracy across all views ([#145](https://github.com/buchenberg/yaah/issues/145)) ([55b099c](https://github.com/buchenberg/yaah/commit/55b099cb4af4b2b0b0a7e5625621eafd072405c5))

## [0.47.0](https://github.com/buchenberg/yaah/compare/v0.46.0...v0.47.0) (2026-08-04)


### Features

* **tui2:** wire to agent loop, break up god file, add OTel metrics ([#143](https://github.com/buchenberg/yaah/issues/143)) ([496d422](https://github.com/buchenberg/yaah/commit/496d422b519f8c3461fcbf864ba3b3ff3ca34352))

## [0.46.0](https://github.com/buchenberg/yaah/compare/v0.45.5...v0.46.0) (2026-08-04)


### Features

* **tui2:** create message-type components as sub-packages under messages/ ([#139](https://github.com/buchenberg/yaah/issues/139)) ([db15b2a](https://github.com/buchenberg/yaah/commit/db15b2a8e5254a3fe2942dae3f7c5574a401fe91))
* **tui2:** wire todo list into right panel as dynamic component ([#141](https://github.com/buchenberg/yaah/issues/141)) ([f167add](https://github.com/buchenberg/yaah/commit/f167add1bab27654f7e9ecc6909e3a1f5abdc5f0))

## [0.45.5](https://github.com/buchenberg/yaah/compare/v0.45.4...v0.45.5) (2026-08-04)


### Code Refactoring

* **pipeline:** remove sub-agent depth-limit middleware ([#137](https://github.com/buchenberg/yaah/issues/137)) ([31b572f](https://github.com/buchenberg/yaah/commit/31b572ff56f18ea57b10d464db192810d2fd3818))

## [0.45.4](https://github.com/buchenberg/yaah/compare/v0.45.3...v0.45.4) (2026-08-04)


### Code Refactoring

* **agent:** split agent.go into focused files ([#134](https://github.com/buchenberg/yaah/issues/134)) ([5e63d37](https://github.com/buchenberg/yaah/commit/5e63d373bcc6bf18b19983ef2cef82fa414c2a31))

## [0.45.3](https://github.com/buchenberg/yaah/compare/v0.45.2...v0.45.3) (2026-08-04)


### Code Refactoring

* complete Loop struct decomposition (P0 [#1](https://github.com/buchenberg/yaah/issues/1)-[#2](https://github.com/buchenberg/yaah/issues/2), P1 [#4](https://github.com/buchenberg/yaah/issues/4), P1 [#6](https://github.com/buchenberg/yaah/issues/6)) ([#131](https://github.com/buchenberg/yaah/issues/131)) ([b26e9e9](https://github.com/buchenberg/yaah/commit/b26e9e97b66ba7691138ade7074453ce856d1522))

## [0.45.2](https://github.com/buchenberg/yaah/compare/v0.45.1...v0.45.2) (2026-08-03)


### Bug Fixes

* **tui:** restore inline todo table rendering from tool args ([#129](https://github.com/buchenberg/yaah/issues/129)) ([d66e312](https://github.com/buchenberg/yaah/commit/d66e312390923615366cbdbcd2e59aa87a053f3d))

## [0.45.1](https://github.com/buchenberg/yaah/compare/v0.45.0...v0.45.1) (2026-08-03)


### Bug Fixes

* use PowerShell helper for self-update on Windows ([#126](https://github.com/buchenberg/yaah/issues/126)) ([83f8ebb](https://github.com/buchenberg/yaah/commit/83f8ebb4c33847eada03dd51d6142511745378a3))

## [0.45.0](https://github.com/buchenberg/yaah/compare/v0.44.0...v0.45.0) (2026-08-03)


### Features

* Copilot provider, OAuth device flow, compaction fixes, sub-agent refactor, and TUI improvements ([#124](https://github.com/buchenberg/yaah/issues/124)) ([e1271e4](https://github.com/buchenberg/yaah/commit/e1271e489989f10b12900a3e740b53f869ca07bd))

## [0.44.0](https://github.com/buchenberg/yaah/compare/v0.43.0...v0.44.0) (2026-07-31)


### Features

* GitHub Copilot provider with OAuth device flow ([#122](https://github.com/buchenberg/yaah/issues/122)) ([830d36b](https://github.com/buchenberg/yaah/commit/830d36b5f81fd1a3b85f0b07a0f7817e223b9ff3))

## [0.43.0](https://github.com/buchenberg/yaah/compare/v0.42.0...v0.43.0) (2026-07-31)


### Features

* add Serina project config + finalize TUI MCP status line removal ([#120](https://github.com/buchenberg/yaah/issues/120)) ([c14d2cf](https://github.com/buchenberg/yaah/commit/c14d2cf4ed05b64bf7f594e8c642279e021bb258))

## [0.42.0](https://github.com/buchenberg/yaah/compare/v0.41.0...v0.42.0) (2026-07-31)


### Features

* web UI session selection, SigNoz observability, 5 new tools, bash Windows fix ([#116](https://github.com/buchenberg/yaah/issues/116)) ([167a35d](https://github.com/buchenberg/yaah/commit/167a35d4d3153164b5cd9fdc7a2daa05777542ee))


### Bug Fixes

* **pubsub:** eliminate race in TestBroker_DefaultBufferSize ([#118](https://github.com/buchenberg/yaah/issues/118)) ([c045984](https://github.com/buchenberg/yaah/commit/c04598465d5cc532e8fdc3af39ee17f774f23ad8))

## [0.41.0](https://github.com/buchenberg/yaah/compare/v0.40.3...v0.41.0) (2026-07-31)


### Features

* web UI command palette + sub-agent orchestration hardening ([#114](https://github.com/buchenberg/yaah/issues/114)) ([3881467](https://github.com/buchenberg/yaah/commit/3881467f1c7ad94365f4e7d1931682f8a78752e6))

## [0.40.3](https://github.com/buchenberg/yaah/compare/v0.40.2...v0.40.3) (2026-07-30)


### Performance Improvements

* promote batching to cardinal rule, halve raw compaction threshold, edit CRLF fix, web UI improvements ([#113](https://github.com/buchenberg/yaah/issues/113)) ([0d0b7df](https://github.com/buchenberg/yaah/commit/0d0b7dfd58dbbd9ca4c20e0c57660dbeb767b397))


### Code Refactoring

* clean messaging layer, fix DeepSeek reasoning_content 400, raise sub-agent defaults ([#111](https://github.com/buchenberg/yaah/issues/111)) ([78b1c08](https://github.com/buchenberg/yaah/commit/78b1c08096958503ed3f1129a4f50bc75f48de3a))

## [0.40.2](https://github.com/buchenberg/yaah/compare/v0.40.1...v0.40.2) (2026-07-30)


### Bug Fixes

* contain error rendering across TUI, REPL, and web UI ([5a37a84](https://github.com/buchenberg/yaah/commit/5a37a8423ca7d5072fd9428635424ebf527fca1a))
* contain error rendering across TUI, REPL, and web UI ([6f94a2e](https://github.com/buchenberg/yaah/commit/6f94a2e535bde80c5354e38efd53229971bdb6bb))
* TUI garbled output, reasoning_content error, tool improvements ([#110](https://github.com/buchenberg/yaah/issues/110)) ([60cbe48](https://github.com/buchenberg/yaah/commit/60cbe480ae51e1a6eb7a36478491a6c355837934))

## [0.40.1](https://github.com/buchenberg/yaah/compare/v0.40.0...v0.40.1) (2026-07-29)


### Bug Fixes

* sync Loop provider/model after LLM client fallback ([91e4729](https://github.com/buchenberg/yaah/commit/91e47291f680401526ea83b3c3d3a398f425f45d))
* sync Loop provider/model after LLM client fallback ([41c2c1c](https://github.com/buchenberg/yaah/commit/41c2c1c1baf9ada7c628b20f131932db8c096967))

## [0.40.0](https://github.com/buchenberg/yaah/compare/v0.39.0...v0.40.0) (2026-07-29)


### Features

* acp-serve command — Agent Communication Protocol server over stdio ([0a6ae17](https://github.com/buchenberg/yaah/commit/0a6ae172113684a9bcf66c223cf1f105145ff060))
* add acp-serve command implementing Agent Communication Protocol ([66a76bd](https://github.com/buchenberg/yaah/commit/66a76bd9ebb6ed3a18c3c213a089eed331246813))


### Bug Fixes

* remove unused types and fields from acp-serve ([a3cb1fc](https://github.com/buchenberg/yaah/commit/a3cb1fc03a2de8b019b8f6862d306bf015a4fbd9))


### Documentation

* add acp-serve to command reference and architecture docs ([d67f3c3](https://github.com/buchenberg/yaah/commit/d67f3c39a1f539c8b72f442f77682499d01269bf))

## [0.39.0](https://github.com/buchenberg/yaah/compare/v0.38.0...v0.39.0) (2026-07-29)


### Features

* variadic min/max in calculate tool ([c9e063e](https://github.com/buchenberg/yaah/commit/c9e063ed7138366b338282cd5dff8210a8a1d390))
* variadic min/max in calculate tool ([a659c05](https://github.com/buchenberg/yaah/commit/a659c05d0aaafc4bba259ec866868a751dda5f14))


### Bug Fixes

* include tool_id in web UI tool.end events for frontend matching ([6a7df0c](https://github.com/buchenberg/yaah/commit/6a7df0cc0c20a4d39bf62bdcedfddac6137d3e83))


### Documentation

* add web UI architecture and event reference ([6ae2e23](https://github.com/buchenberg/yaah/commit/6ae2e23bdad557d8d17c517cc6f73509435fc114))

## [0.38.0](https://github.com/buchenberg/yaah/compare/v0.37.0...v0.38.0) (2026-07-29)


### Features

* add quality gates and session directives ([d78c6e4](https://github.com/buchenberg/yaah/commit/d78c6e4775922fa75289a4a780c95913e8a72b39))

## [0.37.0](https://github.com/buchenberg/yaah/compare/v0.36.3...v0.37.0) (2026-07-28)


### Features

* sub-agent escalation system, compaction fixes, and staleness middleware ([d7958c9](https://github.com/buchenberg/yaah/commit/d7958c9478006847e247fa0ce716acf88a1c29c4))
* sub-agent escalation system, compaction fixes, and staleness middleware ([2b506a0](https://github.com/buchenberg/yaah/commit/2b506a0c93db3c8e3b9538c945444e68a5dabd25))

## [0.36.3](https://github.com/buchenberg/yaah/compare/v0.36.2...v0.36.3) (2026-07-28)


### Bug Fixes

* **pubsub:** eliminate race in TestBroker_DefaultBufferSize ([76a6e3c](https://github.com/buchenberg/yaah/commit/76a6e3cead5bdf1b1be75cb04a5b0711c0f11344))
* **pubsub:** eliminate race in TestBroker_DefaultBufferSize ([9d8410d](https://github.com/buchenberg/yaah/commit/9d8410d4b7a3ea069e9ecaf3a3340894a725afa1))

## [0.36.2](https://github.com/buchenberg/yaah/compare/v0.36.1...v0.36.2) (2026-07-28)


### Bug Fixes

* **tools:** tolerate string-encoded JSON arrays in todowrite args ([631c917](https://github.com/buchenberg/yaah/commit/631c91755216ff5266140faad7eb44839bb0729b))
* **tools:** tolerate string-encoded JSON arrays in todowrite args ([38471d0](https://github.com/buchenberg/yaah/commit/38471d0622b7576c6a0898122a2e6bfa74a907d8))

## [0.36.1](https://github.com/buchenberg/yaah/compare/v0.36.0...v0.36.1) (2026-07-27)


### Bug Fixes

* **agent:** harden reasoning-content preservation for thinking-mode providers ([#89](https://github.com/buchenberg/yaah/issues/89)) ([869a32b](https://github.com/buchenberg/yaah/commit/869a32b626c1d809f5bc416b7d7de560def0d84a))

## [0.36.0](https://github.com/buchenberg/yaah/compare/v0.35.0...v0.36.0) (2026-07-27)


### Features

* **persist:** MCP config consolidation, session token tracking, update automation, session restoration, and repository pattern ([#86](https://github.com/buchenberg/yaah/issues/86)) ([92df0d9](https://github.com/buchenberg/yaah/commit/92df0d9b47f0e2bd545ab21b944650a0ea41045b))
* **subagent:** background delegation, summary budgeting, permission inheritance ([#88](https://github.com/buchenberg/yaah/issues/88)) ([7efa5d8](https://github.com/buchenberg/yaah/commit/7efa5d84aea7982c5a99764b4903cebfcb811f87))

## [0.35.0](https://github.com/buchenberg/yaah/compare/v0.34.0...v0.35.0) (2026-07-27)


### Features

* web UI with Alpine.js + Pico CSS, plus reasoning_content fixes ([#84](https://github.com/buchenberg/yaah/issues/84)) ([adf9d97](https://github.com/buchenberg/yaah/commit/adf9d970817ad21bedaa4ddd2ac1eeb28e394f81))

## [0.34.0](https://github.com/buchenberg/yaah/compare/v0.33.4...v0.34.0) (2026-07-27)


### Features

* **agent:** compaction optimizations — chunked fallback, overflow patterns, events, pruner improvements ([da14394](https://github.com/buchenberg/yaah/commit/da14394f9452b0a2b0b23b847060baf4b8ee60a5))
* **providers:** resolve context window from model metadata with config cap ([af7e4c8](https://github.com/buchenberg/yaah/commit/af7e4c8aa0df07e3ff5aea040f9e52446ad07138))
* **tui:** lolcat thinking, Esc/:stop abort, textarea, reasoning compaction, Session interface, and view layer refactor ([#81](https://github.com/buchenberg/yaah/issues/81)) ([c675b83](https://github.com/buchenberg/yaah/commit/c675b83de749ef688dc3357c54aa7750200150ae))


### Bug Fixes

* **persist:** store and restore reasoning_content across session resume ([c3e0c00](https://github.com/buchenberg/yaah/commit/c3e0c00c3555e3d6451df19c276a160dee2dd48e))

## [0.33.4](https://github.com/buchenberg/yaah/compare/v0.33.3...v0.33.4) (2026-07-26)


### Bug Fixes

* **llm:** DSML ID collision + TUI header/footer redesign ([#80](https://github.com/buchenberg/yaah/issues/80)) ([fa912d2](https://github.com/buchenberg/yaah/commit/fa912d21b82a2ed8ab058f440f7b84b6c27b17b9))
* **llm:** strip DSML markup from streaming tokens in real-time ([#78](https://github.com/buchenberg/yaah/issues/78)) ([35aac20](https://github.com/buchenberg/yaah/commit/35aac2087daa18bb0515bc11d441d20e8de4f60d))

## [0.33.3](https://github.com/buchenberg/yaah/compare/v0.33.2...v0.33.3) (2026-07-24)


### Code Refactoring

* **agent:** engine DI — extract components, add constructor with functional options ([#76](https://github.com/buchenberg/yaah/issues/76)) ([0706c3b](https://github.com/buchenberg/yaah/commit/0706c3b01ba3f46534f1b729838336c63d8fec35))

## [0.33.2](https://github.com/buchenberg/yaah/compare/v0.33.1...v0.33.2) (2026-07-24)


### Bug Fixes

* **tools:** git flags whitelist + OS-aware shell registration ([#74](https://github.com/buchenberg/yaah/issues/74)) ([4e195e1](https://github.com/buchenberg/yaah/commit/4e195e102b2e4019da050c58db83253a23753c15))

## [0.33.1](https://github.com/buchenberg/yaah/compare/v0.33.0...v0.33.1) (2026-07-24)


### Bug Fixes

* **llm:** close DSML parser gaps in non-streaming and mixed-content paths ([#71](https://github.com/buchenberg/yaah/issues/71)) ([9d9a113](https://github.com/buchenberg/yaah/commit/9d9a113d4db3011d2c0faf3d8b825b528bfaa7a3))

## [0.33.0](https://github.com/buchenberg/yaah/compare/v0.32.0...v0.33.0) (2026-07-24)


### Features

* **mcp:** agent-to-agent MCP server with framing auto-detection and OTel tracing ([#68](https://github.com/buchenberg/yaah/issues/68)) ([d8c8ca2](https://github.com/buchenberg/yaah/commit/d8c8ca2e0da7e757f3d3f4a7c418196f15d5a9c3))

## [0.32.0](https://github.com/buchenberg/yaah/compare/v0.31.1...v0.32.0) (2026-07-24)


### Features

* **agent:** convergence steering, context-bloat fixes, stuck-child watchdog ([#67](https://github.com/buchenberg/yaah/issues/67)) ([6b158c5](https://github.com/buchenberg/yaah/commit/6b158c5460d1ea248e1edcbeee7f883cc3d9fde0))
* **agent:** fix progressive context degradation (dual-trigger compaction, reasoning stripping, tool-def cache, payload guard) ([#65](https://github.com/buchenberg/yaah/issues/65)) ([e5f9a3e](https://github.com/buchenberg/yaah/commit/e5f9a3e17dcb4c15a1e4218be7d77f90aa65b3aa))

## [0.31.1](https://github.com/buchenberg/yaah/compare/v0.31.0...v0.31.1) (2026-07-23)


### Code Refactoring

* engine-view separation phases 2-3 ([#62](https://github.com/buchenberg/yaah/issues/62)) ([bc76316](https://github.com/buchenberg/yaah/commit/bc7631624e28ef7a00da24883c286d426e14e28f))

## [0.31.0](https://github.com/buchenberg/yaah/compare/v0.30.0...v0.31.0) (2026-07-23)


### Features

* **agent:** engine-view separation — typed Event interface, View contract, remove callbacks ([#60](https://github.com/buchenberg/yaah/issues/60)) ([469476b](https://github.com/buchenberg/yaah/commit/469476b50e5b63fba7488f7656057ae2f6d71960))

## [0.30.0](https://github.com/buchenberg/yaah/compare/v0.29.0...v0.30.0) (2026-07-23)


### Features

* **agent:** add typed Event interface, View contract, and BrokerView adapter ([#58](https://github.com/buchenberg/yaah/issues/58)) ([de18682](https://github.com/buchenberg/yaah/commit/de1868295cbed76b25a8f2fc672b7e4ac3cbfbf0))

## [0.29.0](https://github.com/buchenberg/yaah/compare/v0.28.0...v0.29.0) (2026-07-23)


### Features

* **agent:** add in-process pub/sub broker for decoupled streaming ([#56](https://github.com/buchenberg/yaah/issues/56)) ([db50e08](https://github.com/buchenberg/yaah/commit/db50e0826e64ab8ec3f8c9e66303261f0c2a8e59))

## [0.28.0](https://github.com/buchenberg/yaah/compare/v0.27.0...v0.28.0) (2026-07-23)


### Features

* framework parity phase 2 — session-affinity headers & wakeup coalescing (4.1, 4.2) ([d27b82e](https://github.com/buchenberg/yaah/commit/d27b82e02e3aff5ea5575b9e4fa4562c8ab0ef63))
* framework parity phase 2 — session-affinity headers & wakeup coalescing (4.1, 4.2) ([d27b82e](https://github.com/buchenberg/yaah/commit/d27b82e02e3aff5ea5575b9e4fa4562c8ab0ef63))

## [0.27.0](https://github.com/buchenberg/yaah/compare/v0.26.0...v0.27.0) (2026-07-23)


### Features

* framework parity phase 1 — correctness & durability ([#52](https://github.com/buchenberg/yaah/issues/52)) ([ccd7a57](https://github.com/buchenberg/yaah/commit/ccd7a570a267ca65925ae4e9057d1893fc900cec))

## [0.26.0](https://github.com/buchenberg/yaah/compare/v0.25.0...v0.26.0) (2026-07-23)


### Features

* add parallel sub-agent preference hint to identity prompt ([985d482](https://github.com/buchenberg/yaah/commit/985d4823e801e9c6348a11044caa04db167698f7))
* per-role overrides, role descriptions in schema, micro-agent roles, trace parity ([f1b48d9](https://github.com/buchenberg/yaah/commit/f1b48d9918fe99cf2a8a85e1cc6a1bcb763be5b4))
* sub-agent efficiency — MaxTurns, ContextWindow, JSONMode, OutputLimit ([11e0da6](https://github.com/buchenberg/yaah/commit/11e0da68c97644feccb6a1e2cd88aef4e808014a))
* sub-agent efficiency — MaxTurns, ContextWindow, JSONMode, OutputLimit ([cc7cf8b](https://github.com/buchenberg/yaah/commit/cc7cf8bd576818f059f415e16fee61a17c5562a7))


### Documentation

* add sub-agent efficiency head-to-head benchmark comparison ([48a8753](https://github.com/buchenberg/yaah/commit/48a87530d3f7185503bcadff873a86a88f64d3ec))

## [0.25.0](https://github.com/buchenberg/yaah/compare/v0.24.0...v0.25.0) (2026-07-22)


### Features

* Phase 2 loop tuning — truncation, skill index, cost propagation, replay recovery, depth hard-code ([1e6ed63](https://github.com/buchenberg/yaah/commit/1e6ed638e292cdfceab8d2295f7ccef651c562e5))
* Phase 2 loop tuning — truncation, skill index, cost propagation, replay recovery, depth hard-code ([a8bb0ff](https://github.com/buchenberg/yaah/commit/a8bb0ffe892b4c82e53de53afb53f80537c37e18))

## [0.24.0](https://github.com/buchenberg/yaah/compare/v0.23.0...v0.24.0) (2026-07-22)


### Features

* token-budgeted compaction survival with boundary alignment ([4ac30fc](https://github.com/buchenberg/yaah/commit/4ac30fc0e9f2583c3363b214c7291d3b162e46dd))
* token-budgeted compaction survival with boundary alignment ([e996b50](https://github.com/buchenberg/yaah/commit/e996b5090a6c32ec42c95b1331c94b75dc7e03f3))

## [0.23.0](https://github.com/buchenberg/yaah/compare/v0.22.0...v0.23.0) (2026-07-22)


### Features

* **agent:** add preflight compaction with configurable estimate factor ([43152bb](https://github.com/buchenberg/yaah/commit/43152bb105bb54f6266b0020ae652dc4be2cc072))
* **agent:** add preflight compaction with configurable estimate factor ([7f86ab5](https://github.com/buchenberg/yaah/commit/7f86ab5783efbcd8eeee4cf77778f3cddba96e75))


### Documentation

* add B4 benchmark results for preflight compaction ([686c237](https://github.com/buchenberg/yaah/commit/686c2371e15d00dfd116ed493d1ce2c6432911b5))

## [0.22.0](https://github.com/buchenberg/yaah/compare/v0.21.0...v0.22.0) (2026-07-22)


### Features

* add soft-prune context management and remove executor cruft ([10296d3](https://github.com/buchenberg/yaah/commit/10296d3464e3d26b9c489dffd509bda8dbbaf9ab))
* add soft-prune context management and remove executor cruft ([c48ce7e](https://github.com/buchenberg/yaah/commit/c48ce7e7c5ed05863c1bd49554a7fc2ed7a6bbea))

## [0.21.0](https://github.com/buchenberg/yaah/compare/v0.20.0...v0.21.0) (2026-07-22)


### Features

* FullTools mode, batching, contract auto-injection, TUI subagent parity ([a740911](https://github.com/buchenberg/yaah/commit/a740911bf4a6bf21c0d29e47046b44bf04a76268))


### Code Refactoring

* **subagents:** rename roles to analyst/developer/tester/reviewer, add custom role discovery ([c98bf61](https://github.com/buchenberg/yaah/commit/c98bf61da9fa1a699020ba75665985df7ca3004b))

## [0.20.0](https://github.com/buchenberg/yaah/compare/v0.19.0...v0.20.0) (2026-07-21)


### Features

* dual-loop executor improvements and agent loop hardening ([41cf6b3](https://github.com/buchenberg/yaah/commit/41cf6b348a41a025869f581d29517595e495c16d))
* dual-loop executor improvements and agent loop hardening ([03b2be3](https://github.com/buchenberg/yaah/commit/03b2be3dce5c50a95e4f6ef88821a5e328999582))

## [0.19.0](https://github.com/buchenberg/yaah/compare/v0.18.0...v0.19.0) (2026-07-21)


### Features

* **agent:** spontaneous delegation, executor self-correction, identity/doc overhaul ([be308b5](https://github.com/buchenberg/yaah/commit/be308b591372710206b04f75bb77fcc9688ff097))
* **agent:** spontaneous delegation, executor self-correction, identity/doc overhaul ([f5da3a6](https://github.com/buchenberg/yaah/commit/f5da3a6f6df51b8d5cd3971979a2100bc576ef33))

## [0.18.0](https://github.com/buchenberg/yaah/compare/v0.17.0...v0.18.0) (2026-07-21)


### Features

* dual-loop execution — inner executor chains tools per outer turn ([deba521](https://github.com/buchenberg/yaah/commit/deba52196412eaf9aaf06de81570be886da1bb24))

## [0.17.0](https://github.com/buchenberg/yaah/compare/v0.16.0...v0.17.0) (2026-07-20)


### Features

* add 'yaah skill create' and 'yaah skill edit' CLI commands ([13faa40](https://github.com/buchenberg/yaah/commit/13faa40ae43b121e2b0cf2eed6a62774aecd59f1))

## [0.16.0](https://github.com/buchenberg/yaah/compare/v0.15.0...v0.16.0) (2026-07-20)


### Features

* add plan tool with CRUD + approval workflow ([3f60250](https://github.com/buchenberg/yaah/commit/3f6025092eb681d2da43dea73e2dd5c5e48b6112))
* **providers:** extract agent session, add configurable provider timeout ([1b58083](https://github.com/buchenberg/yaah/commit/1b5808385a21fbb67f2343f5a357e1a71662faa3))
* **tools:** add http tool for generic REST API calls ([1496c9a](https://github.com/buchenberg/yaah/commit/1496c9a1d36db6564736775aa2cf31f79d38a919))
* **tools:** add replace and json_query tools ([ece1330](https://github.com/buchenberg/yaah/commit/ece13306353f32eed095618d2dc9761eb9d86561))


### Bug Fixes

* **tools:** fix calculate Pratt parser binary operators and right-associativity ([b09d682](https://github.com/buchenberg/yaah/commit/b09d682b752406c18b20c6ca97088d83d76c6914))


### Documentation

* sync tool inventory across identity.md, AGENTS.md, README.md ([a758ed7](https://github.com/buchenberg/yaah/commit/a758ed7547701463aa2672c004e2a542f9f6dc48))
* update tool inventory to include replace, json_query, and http ([b1960d4](https://github.com/buchenberg/yaah/commit/b1960d4ae41f381fdb6cdaf51e8cfe6942bf224b))

## [0.15.0](https://github.com/buchenberg/yaah/compare/v0.14.3...v0.15.0) (2026-07-20)


### Features

* **errorclassify:** structured error classification with provider fallback ([a53f737](https://github.com/buchenberg/yaah/commit/a53f737057d364ba11d5eba7205a7d3701d3f561))
* **errorclassify:** structured error classification with provider fallback ([57b0a53](https://github.com/buchenberg/yaah/commit/57b0a53eee477a2a4f2390e59ed72443948f6d70))


### Bug Fixes

* **errorclassify:** gofmt alignment ([80dfb8f](https://github.com/buchenberg/yaah/commit/80dfb8fc06e91261c27f1d27d22340dd163e50ef))

## [0.14.3](https://github.com/buchenberg/yaah/compare/v0.14.2...v0.14.3) (2026-07-20)


### Bug Fixes

* **ci:** add checkout step to release upload job ([7caa713](https://github.com/buchenberg/yaah/commit/7caa7139a5d3922600abb4fee4f9b70b4ca0aca6))
* **ci:** add checkout to release upload job ([249ca56](https://github.com/buchenberg/yaah/commit/249ca56cc2bd1eaf4f99f5bf390c2150b5344123))

## [0.14.2](https://github.com/buchenberg/yaah/compare/v0.14.1...v0.14.2) (2026-07-20)


### CI / Build

* add cross-compile and upload to release-please workflow ([0165a05](https://github.com/buchenberg/yaah/commit/0165a054e4043f0ce450a0300d965189f338feeb))
* inline build/upload into release-please workflow ([aad2c42](https://github.com/buchenberg/yaah/commit/aad2c4256abf0a1e1e0f07480e036cf9de54336a))

## [0.14.1](https://github.com/buchenberg/yaah/compare/v0.14.0...v0.14.1) (2026-07-20)


### CI / Build

* add .release-please-manifest.json ([cfeb6e7](https://github.com/buchenberg/yaah/commit/cfeb6e7dd56f9d7fc77fd7aca108d982ac255e99))
* add missing .release-please-manifest.json ([9365eb6](https://github.com/buchenberg/yaah/commit/9365eb670a98ae2287c7072262ca84a4d09da7e8))
* add release-please for automated tag and release creation ([1195a73](https://github.com/buchenberg/yaah/commit/1195a7390a54eab66ac74226fe5e98bad4740622))
* add release-please for automated tag and release creation ([a1388f8](https://github.com/buchenberg/yaah/commit/a1388f8459668271383d05d0a7c6c6605897a0e5))
* bump release-please-action to v5 (Node 24) ([97a85b0](https://github.com/buchenberg/yaah/commit/97a85b0484555c1295f77660299e2b115d1c0e8d))
* bump release-please-action to v5 (Node 24) ([3fb78b3](https://github.com/buchenberg/yaah/commit/3fb78b30d600f1105ebb8415441bc56512c4b9de))
