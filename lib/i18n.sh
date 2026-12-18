# shellcheck shell=bash
# Detección de idioma (solo español e inglés) y helper de traducción.

detect_lang() {
    local raw="${GDRIVE_SYNC_LANG:-${LC_ALL:-${LC_MESSAGES:-${LANG:-en}}}}"
    local lower="${raw,,}"
    case "$lower" in
        es|es_*) GDRIVE_SYNC_LANG="es" ;;
        *)       GDRIVE_SYNC_LANG="en" ;;
    esac
}

# Uso: tr_msg "texto en español" "text in English"
tr_msg() {
    if [[ "${GDRIVE_SYNC_LANG:-en}" == "es" ]]; then
        printf '%s' "$1"
    else
        printf '%s' "$2"
    fi
}
