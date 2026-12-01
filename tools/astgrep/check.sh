#!/usr/bin/env bash
# Гейт против хардкода слотов скинов: перечисления имён слотов (bg,
# portrait, logo, header, rank_*) запрещены везде, кроме модуля
# декларации internal/web/skin_slots.go. Сервер скинов, пресеты стилей
# и карточки слотов в UI строятся из декларации, а не из литералов.
#
# Использование: tools/astgrep/check.sh
# Нужен ast-grep (https://ast-grep.github.io): бинарь ищется в PATH как
# ast-grep или sg, либо задаётся переменной AST_GREP=/путь/к/ast-grep.
set -u
cd "$(dirname "$0")/../.." || exit 2

SG="${AST_GREP:-}"
if [ -z "$SG" ]; then
  if command -v ast-grep >/dev/null 2>&1; then
    SG=ast-grep
  elif command -v sg >/dev/null 2>&1; then
    SG=sg
  else
    echo "ast-grep не найден: поставьте ast-grep или задайте AST_GREP=/путь/к/ast-grep" >&2
    exit 2
  fi
fi

fail=0
"$SG" scan -r tools/astgrep/rules/no-slot-enumeration-go.yml internal/ || fail=1
"$SG" scan -r tools/astgrep/rules/no-slot-enumeration-js.yml internal/ || fail=1
if [ "$fail" -eq 0 ]; then
  echo "OK: перечислений слотов вне internal/web/skin_slots.go нет"
fi
exit "$fail"
