#!/bin/sh
# Installs, updates, refreshes and removes the Herdr mod on this Mac, for the
# mod:* tasks: sh herdr/mod.sh install|update|refresh|remove. It only writes in
# mods/agentic-mode in Herdr's folder.
set -eu

name=agentic-mode
src=$(cd "$(dirname "$0")" && pwd)/$name

say() { printf '%s\n' "$*"; }
die() { printf '%s\n' "$*" >&2; exit 1; }

command -v herdr-app >/dev/null 2>&1 ||
    die "herdr-app isn't on the PATH: install Herdr from https://herdr.dev first."

app=${HERDR_APP_HOME:-${HOME:?}/.config/herdr-app}
case $app in
    /*) ;;
    *) die "HERDR_APP_HOME has to be an absolute path, not $app." ;;
esac
dest=$app/mods/$name

installed() { [ -f "$dest/main.js" ]; }

refuse_link() {
    [ ! -L "$dest" ] ||
        die "$dest is a link, and the mod rewrites its own mod.json. Run \`task mod:remove\`, which removes only the link, and then \`task mod:install\`."
}

check() {
    herdr-app check "$1" || die "$2"
}

# Herdr reloads the mod when a file in it is saved, but not a hidden one, so it
# never reads half a file.
save() {
    cp "$1" "$dest/.$2.new"
    mv -f "$dest/.$2.new" "$dest/$2"
}

# mod.json without its palette, which the mod itself fills with the profiles.
without_palette() { sed '/^  "palette": \[/,/^  \]/d' "$1"; }

same_mod_json() {
    [ -f "$dest/mod.json" ] && [ "$(without_palette "$src/mod.json")" = "$(without_palette "$dest/mod.json")" ]
}

layouts_with_block() {
    for layout in "$app"/layouts/*.json; do
        [ -f "$layout" ] || continue
        if grep -Eq "\"mod\"[[:space:]]*:[[:space:]]*\"$name\"" "$layout"; then say "  $layout"; fi
    done
}

seen() { [ -f "$app/seen.json" ] && grep -q "\"$name\"" "$app/seen.json"; }

say_where_the_bar_is() {
    layouts=$(layouts_with_block)
    if [ -n "$layouts" ]; then
        say "The bar shows in the layouts that have its block:"
        say "$layouts"
    elif [ "$1" = seen ]; then
        say "There is no bar yet: Herdr docks a mod only the first time it sees it, and no layout has its block now."
        say "To add it, put this in the \"children\" of a column in a layout in $app/layouts:"
        say "  { \"id\": \"$name\", \"type\": \"block\", \"size\": { \"px\": 26 }, \"content\": { \"mod\": \"$name\" } }"
    else
        say "Herdr docks the bar at the bottom of the shown layout, now or when its window opens."
    fi
}

copy() {
    check "$src" "The mod in this checkout is broken, so nothing in Herdr changed."

    before=new
    if seen; then before=seen; fi

    changed=
    mkdir -p "$dest"
    if ! same_mod_json; then
        save "$src/mod.json" mod.json
        changed="$changed mod.json"
    fi
    if ! cmp -s "$src/main.js" "$dest/main.js"; then
        save "$src/main.js" main.js
        changed="$changed main.js"
    fi

    if [ -z "$changed" ]; then
        say "The mod in $dest is already the one of this checkout."
    else
        check "$dest" "The copy in $dest doesn't pass its check. An open Herdr keeps the previous version running."
        say "Copied to $dest:$changed"
    fi
    say_where_the_bar_is "$before"
}

case ${1:-} in
    install)
        refuse_link
        copy
        ;;
    update)
        refuse_link
        installed || die "The mod isn't installed in $app: \`task mod:install\` installs it."
        copy
        ;;
    refresh)
        refuse_link
        installed || die "The mod isn't installed in $app: \`task mod:install\` installs it."
        save "$dest/main.js" main.js
        say "Saved $dest/main.js again, unchanged: an open Herdr reloads the mod. \`herdr-app status\` shows an error if that fails."
        ;;
    remove)
        if [ -e "$dest" ] || [ -L "$dest" ]; then
            rm -rf "$dest"
            say "Removed $dest."
        else
            say "The mod isn't installed in $app."
        fi
        layouts=$(layouts_with_block)
        if [ -n "$layouts" ]; then
            say "Its block is still in:"
            say "$layouts"
            say "Delete the block with \"mod\": \"$name\" there, or leave it when you'll install the mod again: the block brings the bar back."
        fi
        if [ -f "$app/keys.json" ] && grep -q "\"$name\\." "$app/keys.json"; then
            say "A key for it is still in $app/keys.json."
        fi
        ;;
    *) die "usage: sh herdr/mod.sh install|update|refresh|remove" ;;
esac
