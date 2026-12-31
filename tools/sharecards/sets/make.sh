#!/bin/zsh
# The pictures behind the Photo look of share cards. Needs Blender, ffmpeg and cwebp.
#   make.sh              every picture, at full size (about 10 minutes)
#   make.sh lemons 40 32 one of them, at 40% and 32 samples, to look at
set -e
D=${0:A:h}; OUT=$D/../../../internal/sharecards/sets; T=$(mktemp -d)
B=${BLENDER:-/Applications/Blender.app/Contents/MacOS/Blender}
names=(${1:-flowers balloon wall lavender chair lemons hedge lamp dunes balloons}); names=(${=names})
for n in $names; do
  $B -b --factory-startup -P $D/$n.py -- $T/$n 1080 1920 ${2:-100} ${3:-110} | grep -E "RENDERED|rror"
  $B -b --factory-startup -P $D/$n.py -- $T/$n-wide 1200 630 ${2:-100} ${3:-110} | grep -E "RENDERED|rror"
  for f in $T/$n*.png; do
    size=(1080 1920); [[ $f == *-wide* ]] && size=(1200 630)
    crop=()
    if [[ $f == *-front* && ${2:-100} == 100 ]]; then # the empty top of what stands in front is cut off: less to unpack
      y=$(ffmpeg -hide_banner -i $f -vf "alphaextract,cropdetect=limit=6:round=2:reset=0:skip=0" -frames:v 1 -f null - 2>&1 | sed -n 's/.* y1:\([0-9]*\).*/\1/p' | tail -1)
      y=$(( y > 60 ? (y - 60) / 2 * 2 : 0 )); crop=(-crop 0 $y $size[1] $(( size[2] - y )))
      cwebp -quiet -q 84 -alpha_q 92 -m 6 $crop $f -o $OUT/${f:t:r}.webp
      continue
    fi
    cwebp -quiet -q 84 -alpha_q 92 -m 6 -resize $size $f -o $OUT/${f:t:r}.webp
  done
done
