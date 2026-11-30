# Security Policy

## Supported versions

Only the latest release of Immich Kiosk receives security fixes. If you're running an older version, please upgrade before reporting.

## Reporting a vulnerability

**Please do not open a public issue, discussion or pull request for security problems.**

Report vulnerabilities privately through GitHub:

1. Go to the [Security tab](https://github.com/damongolding/immich-kiosk/security) of this repository.
2. Click **Report a vulnerability**.

Please include:

- The Kiosk version (or commit) you tested against
- How Kiosk was configured (e.g. password set or not, relevant config/URL options)
- Steps to reproduce, ideally a minimal URL or request
- What an attacker can achieve

## What to expect

Immich Kiosk is maintained by one person in their spare time, so these are aims rather than guarantees:

- I'll acknowledge your report within a few days.
- Confirmed issues will be fixed in the next release where possible.
- Once a fix is released I'll publish a GitHub Security Advisory and credit you, unless you'd prefer to stay anonymous.

## Scope

In scope:

- Issues in Immich Kiosk itself, e.g. cross-site scripting, authentication/password bypass, exposure of the Immich API key, or ways to make Kiosk send unintended requests to Immich.

Out of scope:

- Vulnerabilities in Immich itself. Please report those to the [Immich project](https://github.com/immich-app/immich/security).
- Access to Kiosk endpoints on an instance with no password configured. These are intentionally open; protect them with a password or your network setup.
- Issues that need an attacker to already control the Kiosk config file or the host it runs on.
