# Changelog

All notable changes to this project are documented in this file.

## [Unreleased]

## [0.1.0] - 2026-03-19

### Added
- Initial Go CLI crawler with flags for:
  - `-url` (start URL)
  - `-selector` (ID selector for content extraction)
  - `-max-pages`
  - `-out`
  - `-timeout`
- JSON export of crawl results with page URL, title, selector ID, and extracted HTML.
- Optional menu extraction and crawl seeding via `-menu-selector` (ID-based, element type agnostic).
- Elementor template export via `-elementor-dir` (one template JSON per matched page).
- ZIP packaging for Elementor exports via `-elementor-zip`.
- Charset decoding for legacy pages (e.g. ISO-8859-1 / Windows-1252) to preserve German umlauts.
- Documentation in `README.md` for crawler usage and Elementor export workflow.

### Changed
- Host matching now treats `www.example.com` and `example.com` as same-site for crawl scope.
- HTTP-error and non-HTML pages are skipped and listed in `skipped_errors`.
- Crawl statistics updated so `pages_visited` counts only successful HTML fetches.
- Elementor exporter now maps content to plain widgets where possible:
  - headings -> `heading`
  - paragraphs/lists/tables/blockquote -> `text-editor`
  - images -> `image`
  - standalone links -> `button`
- HTML container elements (`div`, `section`, `article`) are traversed to produce widget-level content.

### Fixed
- Invalid Elementor import issue caused by using crawl dataset (`pages.json`) as template file.
- Malformed character output for umlauts and special characters from legacy encoded HTML pages.
