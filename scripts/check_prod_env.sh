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

for key in DB_HOST DB_PORT DB_USER DB_PASSWORD DB_NAME REDIS_HOST REDIS_PORT REDIS_PASSWORD; do
    require "$key"
done

# The database and Redis are managed services, reached over the internet:
# only encrypted connections.
case "$(value DB_SSLMODE)" in
    require|verify-ca|verify-full) ;;
    *) fail "DB_SSLMODE must be require (or verify-ca / verify-full) for a managed database" ;;
esac
[ "$(value REDIS_TLS)" = "true" ] || fail "REDIS_TLS must be true for a managed Redis/Valkey"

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
require GOOGLE_CLIENT_IDS "Google sign-in is refused without it"
require EMAIL_FROM_ADDRESS "no email can be sent without it"
if [ -z "$(value RESEND_API_KEY)$(value ZEPTOMAIL_API_KEY)$(value BREVO_API_KEY)" ]; then
    fail "no email provider has an API key (RESEND_API_KEY, ZEPTOMAIL_API_KEY or BREVO_API_KEY)"
fi
[ -n "$(value APPLE_CLIENT_IDS)" ] || warn "APPLE_CLIENT_IDS is empty: Sign in with Apple is refused"
require TURNSTILE_SECRET_KEY "the app refuses to start without it"
case "$(value TURNSTILE_SECRET_KEY)" in
    [123]x0000000000000000000000000000000AA) fail "TURNSTILE_SECRET_KEY is a Cloudflare test key: use the widget's real secret key" ;;
esac
require BASIC_AUTH_USER
require BASIC_AUTH_PASS
[ "$(value BASIC_AUTH_PASS)" = "swipee-secret-2026" ] && warn "BASIC_AUTH_PASS is the public example value from .env.example"

# Media storage: each provider whose bucket is set is offered in the dashboard.
if [ -z "$(value S3_BUCKET)$(value GCS_BUCKET)$(value ORACLE_BUCKET)" ]; then
    fail "no storage has a bucket (S3_BUCKET, GCS_BUCKET or ORACLE_BUCKET): media uploads (profile photos, chat attachments) will be disabled"
fi
if [ -n "$(value S3_BUCKET)" ]; then
    [ -n "$(value S3_ACCESS_KEY)" ] || warn "S3_ACCESS_KEY is empty (fine only when the host provides AWS credentials)"
fi
if [ -n "$(value GCS_BUCKET)" ]; then
    require GCS_ACCESS_KEY "storage 'gcs'"
    require GCS_SECRET_KEY "storage 'gcs'"
fi
if [ -n "$(value ORACLE_BUCKET)" ]; then
    for key in ORACLE_NAMESPACE ORACLE_REGION ORACLE_ACCESS_KEY ORACLE_SECRET_KEY; do
        require "$key" "storage 'oracle'"
    done
fi
for p in S3 GCS ORACLE; do
    if [ -n "$(value "${p}_BUCKET")" ] && [ -z "$(value "${p}_PUBLIC_URL")" ]; then
        warn "${p}_PUBLIC_URL is empty: public media will be served through signed URLs"
    fi
done

[ -n "$(value ALLOWED_ORIGINS)" ] || echo "ℹ️  ALLOWED_ORIGINS is empty: no browser origin (e.g. the web app) may use the API; native apps are unaffected"

echo
if [ "$errors" -gt 0 ]; then
    echo "❌ $errors problem(s) to fix before deploying ($warnings warning(s))."
    exit 1
fi
echo "✅ $ENV_FILE looks ready ($warnings warning(s))."
