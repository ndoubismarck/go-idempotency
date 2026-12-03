# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). Each module is tagged separately;
entries note which modules changed.

## [Unreleased]

### Fixed

- Core: informational responses (1xx, such as `103 Early Hints`) written by a
  handler are passed through to the client and no longer mistaken for the
  final status. Previously the handler's real status was dropped, the client
  received a 200 and the 1xx status was stored for replay.

## [0.1.0] - 2026-12-02

Initial release.

[0.1.0]: https://github.com/ndoubismarck/go-idempotency/releases/tag/v0.1.0
