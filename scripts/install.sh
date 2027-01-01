#!/bin/sh
# Installs the downloaded Kairo for this user. Run it from the unpacked folder.
set -e
cd "$(dirname "$0")"
app="$HOME/.local/share/kairo-app"
mkdir -p "$HOME/.local/bin" "$HOME/.local/share/applications" "$app"
cp kairo "$HOME/.local/bin/kairo.new"
mv -f "$HOME/.local/bin/kairo.new" "$HOME/.local/bin/kairo"
cp -r kairo-app/. "$app/"
sed "s|@APP@|$app|g" kairo-app.desktop > "$HOME/.local/share/applications/dev.kairo.kairo_app.desktop"
echo "Installed. First time: run 'kairo init', then follow SETUP.md. Update: run 'systemctl --user restart kairo' and reopen the app."
