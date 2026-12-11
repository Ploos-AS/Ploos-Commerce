# Administrator authentication

The portal enables Commerce Admin when `COMMERCE_ADMIN_PASSWORD_FILE` points to a readable private Argon2id credential file. The initial identity is a single operator. Provision a unique password of at least 16 bytes. Argon2id uses a random salt, 19 MiB memory, two passes and one lane. [OWASP password storage guidance](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)

With the reviewed image staged and `catalog_volume` set to the reviewed existing volume name, provision the credential inside that volume as the image's non-root user. The command uses a terminal for hidden entry and directs only the hash to disk.

```bash
docker run --rm -it --pull=never --network none \
  --mount "type=volume,src=$catalog_volume,dst=/catalog" \
  --entrypoint sh "$approved_image" -ec '
    umask 077
    file=$(mktemp /catalog/.admin-password.XXXXXX)
    trap "rm -f -- \"$file\"" EXIT
    ploos-commerce admin hash-password > "$file"
    chmod 0400 "$file"
    mv -f -- "$file" /catalog/.commerce-admin-password
  '
```

Set `COMMERCE_ADMIN_PASSWORD_FILE=/catalog/.commerce-admin-password` in the reviewed portal Compose override and recreate the portal during the approved upgrade. Use HTTPS at the configured `PORTAL_ORIGIN`. Keep the existing backend loopback-only. Test in a private browser window. Confirm a signed-out user is redirected to login and an unauthenticated POST is rejected.

To rotate, repeat the provisioning command with a new password, then recreate the portal on the same image and volume. The credential is loaded at startup. Restart invalidates sessions. To deactivate, remove `COMMERCE_ADMIN_PASSWORD_FILE` from the effective deployment and recreate the portal. The admin database remains on the volume. Keep scheduled and public export settings off in the reviewed environment.

The local credential verifier, session issuance and resource handlers have separate boundaries. A future OIDC integration can issue the same authenticated session after validating the provider callback. This release uses local credentials and does not need a Ploos Identity service.

Ploos Identity currently documents a planned authentik OIDC service. No deployed login endpoint or client configuration is required for this release. A future Commerce client will need a reviewed issuer and callback registration, and a separate mapping from the federated identity to the Commerce operator role. [Ploos Identity architecture and status](https://github.com/Ploos-AS/Ploos-Identity)
