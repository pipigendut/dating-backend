#!/bin/bash
# Checks a production env file before deploying: every setting the app refuses
# to start without, and settings that were renamed and would be silently ignored.
#
#   ./scripts/check_prod_env.sh [.env.production]
#
# Exits non-zero when something must be fixed. Warnings do not fail the check.

ENV_FILE="${1:-.env.production}"

if [ ! -f "$ENV_FILE" ]; then
    echo "❌ $ENV_FILE not found. Create it from .env.example."
    exit 1
fi

errors=0
warnings=0
fail() { echo "❌ $1"; errors=$((errors + 1)); }
warn() { echo "⚠️  $1"; warnings=$((warnings + 1)); }

# value KEY: the value of KEY in the env file, without quotes or inline comments.
value() {
    grep -E "^[[:space:]]*$1=" "$ENV_FILE" | tail -n 1 | cut -d= -f2- \
        | sed -e 's/[[:space:]]#.*$//' -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'$/\1/"
}
has() { grep -qE "^[[:space:]]*$1=" "$ENV_FILE"; }

require() {
    [ -n "$(value "$1")" ] || fail "$1 is required${2:+ ($2)}"
}

echo "Checking $ENV_FILE ..."

[ "$(value APP_ENV)" = "production" ] || fail "APP_ENV must be 'production' (it is '$(value APP_ENV)')"

for key in DB_HOST DB_PORT DB_USER DB_PASSWORD DB_NAME REDIS_HOST REDIS_PORT; do
    require "$key"
done

# The app refuses to start in production without these.
secret="$(value JWT_SECRET)"
if [ -z "$secret" ]; then
    fail "JWT_SECRET is required (generate one with: openssl rand -hex 32)"
elif [ "$secret" = "dev-insecure-secret-change-me" ]; then
    fail "JWT_SECRET is the development placeholder"
elif [ "${#secret}" -lt 32 ]; then
    fail "JWT_SECRET is too short (${#secret} characters, need at least 32)"
fi
admin_secret="$(value ADMIN_JWT_SECRET)"
if [ -z "$admin_secret" ]; then
    fail "ADMIN_JWT_SECRET is required (generate one with: openssl rand -hex 32)"
elif [ "${#admin_secret}" -lt 32 ]; then
    fail "ADMIN_JWT_SECRET is too short (${#admin_secret} characters, need at least 32)"
elif [ "$admin_secret" = "$secret" ]; then
    fail "ADMIN_JWT_SECRET must differ from JWT_SECRET"
fi
totp_key="$(value ADMIN_TOTP_KEY)"
if [ -z "$totp_key" ]; then
    fail "ADMIN_TOTP_KEY is required: it encrypts admins' 2FA secrets (generate one with: openssl rand -hex 32)"
elif [ "${#totp_key}" -lt 32 ]; then
    fail "ADMIN_TOTP_KEY is too short (${#totp_key} characters, need at least 32)"
elif [ "$totp_key" = "$admin_secret" ]; then
    fail "ADMIN_TOTP_KEY must differ from ADMIN_JWT_SECRET"
fi
require BASIC_AUTH_USER
require BASIC_AUTH_PASS
[ "$(value BASIC_AUTH_PASS)" = "swipee-secret-2026" ] && warn "BASIC_AUTH_PASS is the public example value from .env.example"

# Media storage.
storages="$(value STORAGES)"
if [ -z "$storages" ]; then
    fail "STORAGES is empty: media uploads (profile photos, chat attachments) will be disabled"
else
    for name in $(echo "$storages" | tr ',' ' '); do
        prefix="STORAGE_$(echo "$name" | tr '[:lower:]-.' '[:upper:]__')_"
        require "${prefix}BUCKET" "storage '$name'"
        [ -n "$(value "${prefix}ACCESS_KEY")" ] || warn "${prefix}ACCESS_KEY is empty (fine only when the host provides credentials)"
        [ -n "$(value "${prefix}PUBLIC_URL")" ] || warn "${prefix}PUBLIC_URL is empty: public media will be served through signed URLs"
    done
    for selector in MEDIA_PUBLIC_STORAGE MEDIA_PRIVATE_STORAGE; do
        selected="$(value "$selector")"
        if [ -n "$selected" ] && ! echo ",$storages," | tr -d ' ' | grep -qi ",$selected,"; then
            fail "$selector=$selected is not one of STORAGES ($storages)"
        fi
    done
fi

# Settings that were renamed: the old names are ignored by the app.
for old in STORAGE_PROVIDER S3_ACCESS_KEY S3_SECRET_KEY S3_ENDPOINT S3_REGION S3_BUCKET_NAME S3_PUBLIC_URL; do
    has "$old" && warn "$old is no longer read; use STORAGES and STORAGE_<NAME>_* (see .env.example)"
done

has FACE_VERIFICATION_PROVIDER && warn "FACE_VERIFICATION_PROVIDER is no longer read; the engine is chosen by the face_verification_mode app config (auto_onnx | auto_mock | manual)"

# Face verification assets moved under lib/face-verification/.
if has ONNX_MODEL_PATH || has ONNXRUNTIME_SHARED_LIBRARY_PATH; then
    for key in ONNX_MODEL_PATH ONNXRUNTIME_SHARED_LIBRARY_PATH; do
        path="$(value "$key")"
        if [ -n "$path" ] && ! echo "$path" | grep -q "lib/face-verification/"; then
            fail "$key=$path points at the old location; it now lives under ./lib/face-verification/"
        fi
    done
fi

[ -n "$(value WS_ALLOWED_ORIGINS)" ] || echo "ℹ️  WS_ALLOWED_ORIGINS is empty: only the app's own host may open WebSockets from a browser (native apps are unaffected)"

echo
if [ "$errors" -gt 0 ]; then
    echo "❌ $errors problem(s) to fix before deploying ($warnings warning(s))."
    exit 1
fi
echo "✅ $ENV_FILE looks ready ($warnings warning(s))."
