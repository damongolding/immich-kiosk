# Changelog

## 0.49.0 (2026-12-31)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### 🚀 New Features
* feat: image URLs by @damongolding in https://github.com/damongolding/immich-kiosk/pull/979
* feat: image delivery by @damongolding in https://github.com/damongolding/immich-kiosk/pull/982
* feat: video cache duration by @damongolding in https://github.com/damongolding/immich-kiosk/pull/983
* Increase the recommended cache time of images to a year by @pR0Ps in https://github.com/damongolding/immich-kiosk/pull/990
* feat: collage layout by @damongolding in https://github.com/damongolding/immich-kiosk/pull/984
* feat: image data endpoint by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1001
* feat: dim blurred backgrounds by scaling vs. offsetting pixel values by @pR0Ps in https://github.com/damongolding/immich-kiosk/pull/996
* feat: video playback limit by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1004
* feat: keep the current asset on screen while Immich is offline by @Vezajin in https://github.com/damongolding/immich-kiosk/pull/999
* feat: image endpoint history by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1017
* feat: hide album names by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1013
* Add optional region abbreviations to location captions by @mcanning in https://github.com/damongolding/immich-kiosk/pull/1010
### ⚡ Fixes
* fix: history processing by @damongolding in https://github.com/damongolding/immich-kiosk/pull/974
* fix: splitview landscape more info overlay by @damongolding in https://github.com/damongolding/immich-kiosk/pull/977
* fix: pwd start url by @damongolding in https://github.com/damongolding/immich-kiosk/pull/981
* fix: retry failed req by @damongolding in https://github.com/damongolding/immich-kiosk/pull/987
* fix: all assets fallback by @damongolding in https://github.com/damongolding/immich-kiosk/pull/988
* fix: stacked assets by @damongolding in https://github.com/damongolding/immich-kiosk/pull/989
* Apply date formatting to dates shown in the more info view by @pR0Ps in https://github.com/damongolding/immich-kiosk/pull/991
* fix: videos showing a blurred background when background_blur is off by @pR0Ps in https://github.com/damongolding/immich-kiosk/pull/993
* fix: test serve method by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1003
* fix: immich offline logging helpers by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1008
* fix: random push and slide transitions for videos by @Holzhaus in https://github.com/damongolding/immich-kiosk/pull/1014
* fix: resume the slideshow after sleep mode by @Holzhaus in https://github.com/damongolding/immich-kiosk/pull/1019
* fix: redact weather API key in request errors by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1021
### 📓 Documentation
* chore: update branch flow in AGENTS.md for release-please by @damongolding in https://github.com/damongolding/immich-kiosk/pull/995
### 🔨 Maintenance
* task: stale by @damongolding in https://github.com/damongolding/immich-kiosk/pull/976
* task: deps by @damongolding in https://github.com/damongolding/immich-kiosk/pull/992
* perf: optimize the size of blurred images by @pR0Ps in https://github.com/damongolding/immich-kiosk/pull/994
* feat: avoid re-encoding previews where possible by @pR0Ps in https://github.com/damongolding/immich-kiosk/pull/998
* chore: remove unraid.md and Unraid template generator trigger by @damongolding in https://github.com/damongolding/immich-kiosk/pull/1005

## New Contributors
* @pR0Ps made their first contribution in https://github.com/damongolding/immich-kiosk/pull/990
* @Vezajin made their first contribution in https://github.com/damongolding/immich-kiosk/pull/999
* @Holzhaus made their first contribution in https://github.com/damongolding/immich-kiosk/pull/1014
* @mcanning made their first contribution in https://github.com/damongolding/immich-kiosk/pull/1010

**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.48.1...v0.49.0

## 0.48.1 (2026-11-30)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### ⚡ Fixes
* fix: immich API retries, connection reuse and docker build caching by @damongolding in https://github.com/damongolding/immich-kiosk/pull/966
* fix: prefetch cache race dropping or repeating assets by @damongolding in https://github.com/damongolding/immich-kiosk/pull/967
* fix: video error fallback by @damongolding in https://github.com/damongolding/immich-kiosk/pull/968
* fix: use caller context for demo login by @damongolding in https://github.com/damongolding/immich-kiosk/pull/969
* fix: xss patch by @damongolding in https://github.com/damongolding/immich-kiosk/pull/972
### 🔨 Maintenance
* task: routes coverage by @damongolding in https://github.com/damongolding/immich-kiosk/pull/971


**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.48.0...v0.48.1

## 0.48.0 (2026-11-23)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### 🚀 New Features
* feat: splitview source by @damongolding in https://github.com/damongolding/immich-kiosk/pull/960
### ⚡ Fixes
* fix: facepoint clamp by @damongolding in https://github.com/damongolding/immich-kiosk/pull/964
### 🔨 Maintenance
* task: apple container local support by @damongolding in https://github.com/damongolding/immich-kiosk/pull/961
* chore: deps by @damongolding in https://github.com/damongolding/immich-kiosk/pull/957
* chore: deps by @damongolding in https://github.com/damongolding/immich-kiosk/pull/965


**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.47.1...v0.48.0

## 0.47.1 (2026-11-09)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### ⚡ Fixes
* fix: video safe URLS by @damongolding in https://github.com/damongolding/immich-kiosk/pull/955
### 🔨 Maintenance
* chore: openapi by @damongolding in https://github.com/damongolding/immich-kiosk/pull/953


**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.47.0...v0.47.1

## 0.47.0 (2026-11-05)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### 🚀 New Features
* feat: raw filters query_only by @damongolding in https://github.com/damongolding/immich-kiosk/pull/950
### ⚡ Fixes
* fix: iframe srcdoc by @damongolding in https://github.com/damongolding/immich-kiosk/pull/947
* fix: redact and allow none in URL for raw filters by @damongolding in https://github.com/damongolding/immich-kiosk/pull/948


**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.46.0...v0.47.0

## 0.46.0 (2026-11-03)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### 🚀 New Features
* feat: raw filters by @damongolding in https://github.com/damongolding/immich-kiosk/pull/940
### 🔨 Maintenance
* chore: actions bumps by @damongolding in https://github.com/damongolding/immich-kiosk/pull/943
### Other changes
* feature: expose Immich asset ID in image response header by @reddaltoids in https://github.com/damongolding/immich-kiosk/pull/937
* feat: multiuser timelines by @damongolding in https://github.com/damongolding/immich-kiosk/pull/938

## New Contributors
* @reddaltoids made their first contribution in https://github.com/damongolding/immich-kiosk/pull/937

**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.45.2...v0.46.0

## 0.45.2 (2026-10-22)

<!-- Release notes generated using configuration in .github/release.yml at main -->

## What's Changed
### ⚡ Fixes
* fix: use milliseconds for hx-request timeout by @zackpollard in https://github.com/damongolding/immich-kiosk/pull/934
* fix: bind client data when url queries are disabled by @zackpollard in https://github.com/damongolding/immich-kiosk/pull/933
### 🔨 Maintenance
* fix: release test by @damongolding in https://github.com/damongolding/immich-kiosk/pull/924

## New Contributors
* @zackpollard made their first contribution in https://github.com/damongolding/immich-kiosk/pull/934

**Full Changelog**: https://github.com/damongolding/immich-kiosk/compare/v0.45.0...v0.45.2
