# CI and quality

GitHub-hosted Linux runner checks formatting, vet, race-enabled tests, coverage output, CLI build and smoke tests, and govulncheck. Go 1.26.x is the proposed CI toolchain; go.mod retains its minimum version. Review action versions and scanner compatibility in the first run. No deployment, secrets or write permissions. Coverage is reported without an arbitrary threshold. Branch protection and required checks must be configured separately. Action tags should be replaced with verified immutable commit pins in a subsequent hardening step.
