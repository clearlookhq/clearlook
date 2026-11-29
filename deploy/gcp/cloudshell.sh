#!/bin/sh
# Clearlook on Google Cloud (YC-20). "Open in Cloud Shell" clones the repo and you run:
#   sh deploy/gcp/cloudshell.sh
# It makes one Compute Engine VM (e2-small, Debian 12, a 30 GB disk, a fixed IP, ports 80/443/8000
# open) in your current project and installs Clearlook on it. You pay Google; Clearlook is free.
# Settings: CLEARLOOK_ZONE (default us-central1-a), CLEARLOOK_MACHINE (default e2-small),
#           CLEARLOOK_DOMAIN (optional: HTTPS once its A record points at the IP printed below).
set -eu
ZONE="${CLEARLOOK_ZONE:-us-central1-a}"
REGION="${ZONE%-*}"
MACHINE="${CLEARLOOK_MACHINE:-e2-small}"
DOMAIN="${CLEARLOOK_DOMAIN:-}"
PROJECT=$(gcloud config get-value project 2>/dev/null)
[ -n "$PROJECT" ] || { echo "Pick a project first: gcloud config set project YOUR_PROJECT"; exit 1; }

echo "Setting up Clearlook in project $PROJECT ($ZONE, $MACHINE)"
gcloud services enable compute.googleapis.com --quiet
gcloud compute addresses create clearlook-ip --region "$REGION" --quiet 2>/dev/null || true
IP=$(gcloud compute addresses describe clearlook-ip --region "$REGION" --format='value(address)')
gcloud compute firewall-rules create clearlook-web --allow tcp:80,tcp:443,tcp:8000 --target-tags clearlook --quiet 2>/dev/null || true
gcloud compute instances create clearlook \
  --zone "$ZONE" --machine-type "$MACHINE" \
  --image-family debian-12 --image-project debian-cloud \
  --boot-disk-size 30GB --boot-disk-type pd-balanced \
  --address "$IP" --tags clearlook \
  --metadata startup-script="#!/bin/sh
[ -x /usr/local/bin/platform ] || curl -fsSL https://get.clearlook.dev | PLATFORM_DOMAIN='$DOMAIN' sh" \
  --quiet

echo
echo "  Clearlook is installing on $IP (about 2 minutes)."
if [ -n "$DOMAIN" ]; then
  echo "  Point $DOMAIN's A record at $IP, then open https://$DOMAIN"
else
  echo "  Then open http://$IP:8000"
fi
echo "  Your one-time setup link:"
echo "    gcloud compute instances get-serial-port-output clearlook --zone $ZONE | grep setup="
