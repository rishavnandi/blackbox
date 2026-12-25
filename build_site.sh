#!/bin/sh
set -eu
rm -rf public
mkdir -p public/demo
cp site/*.html site/*.js site/*.css site/recorder.webp public/
cp -R site/fonts public/
cp -R web/. public/demo/
cp web/favicon.svg public/
# The public demo must never try to authenticate to a private installation.
sed 's/? params.get("demo") : null;/? params.get("demo") : "reboots";/' web/app.js >public/demo/app.js
