#!/bin/sh
# Regenerate synthetic single-IDR Annex B fixtures locally with FFmpeg + libx264.
set -eu
cd "$(dirname "$0")"
for size in 1280x720 640x480 720x1280; do
  ffmpeg -loglevel error -y -f lavfi -i "nullsrc=s=$size,geq=lum='if(lte((X-W/2)^2+(Y-H/2)^2,90^2),235,92)':cb=128:cr=128" \
    -frames:v 1 -c:v libx264 -threads 1 -profile:v baseline -qp 16 -f h264 "$size.h264"
done
