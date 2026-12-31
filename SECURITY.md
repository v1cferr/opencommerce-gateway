# Security policy

Pre-alpha research software; no supported production release yet. Do not use for financial transactions or rely on it as the sole source for purchasing decisions.

Report vulnerabilities privately through [GitHub private vulnerability reporting](https://github.com/v1cferr/opencommerce-gateway/security/advisories/new). Do not post secrets or exploit details in public issues.

Threats: prompt injection, SSRF/DNS rebinding, malicious MCP providers, credential leakage, incorrect prices/variants, resource exhaustion and future duplicate payments. Use localhost binding by default, explicit authentication for remote access, bounded requests, restricted browser workers, secret redaction and data minimization. Do not place provider credentials in source control. Payment functionality is disabled and outside MVP. See the [threat model](docs/THREAT_MODEL.md) for current controls and planned mitigations.
