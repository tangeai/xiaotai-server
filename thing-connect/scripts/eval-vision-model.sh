#!/usr/bin/env bash
# Opt-in real multimodal vision model evaluation wrapper for AI 识图.
# Reads DASHSCOPE_API_KEY exclusively from the environment and writes
# Markdown/CSV reports to output/image-recognition/real-model-eval/ (gitignored).
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  DASHSCOPE_API_KEY=<key> ./thing-connect/scripts/eval-vision-model.sh <manifest.json>

Description:
  Runs the opt-in real multimodal model evaluation (TestEvalRealVisionModel)
  against a local sample directory described by manifest.json, invoking the
  production VisionProvider / PoolVision pipeline and writing eval-report.md
  and eval-report.csv to output/image-recognition/real-model-eval/ (untracked).

Template:
  thing-connect/testdata/vision-eval/manifest.example.json

Optional environment variables:
  DASHSCOPE_BASE_URL       OpenAI-compatible endpoint (default DashScope compatible-mode/v1)
  VISION_EVAL_MODEL        Override vision model name (default scheme model, e.g. qwen3-vl-plus)
  VISION_EVAL_CRITICAL_MIN Override critical_min_confidence (0-1, default 0.8)
  VISION_EVAL_CONCURRENCY  Worker concurrency (1-8, default 2)
  VISION_EVAL_OUT          Report output directory (default <repo>/output/image-recognition/real-model-eval)
  VISION_EVAL_OSS_ENDPOINT Optional OSS endpoint to test full PoolVision presigned URL path
  VISION_EVAL_OSS_REGION   Required when VISION_EVAL_OSS_ENDPOINT is set
  VISION_EVAL_OSS_BUCKET   Required when VISION_EVAL_OSS_ENDPOINT is set
  VISION_EVAL_OSS_AK       Required when VISION_EVAL_OSS_ENDPOINT is set
  VISION_EVAL_OSS_SK       Required when VISION_EVAL_OSS_ENDPOINT is set
  VISION_EVAL_OSS_PREFIX   Optional OSS key prefix (default vision-eval)
  VISION_EVAL_OSS_PATH_STYLE Optional true/false (default false)

Security:
  DASHSCOPE_API_KEY and OSS secrets are read only from environment variables and
  are never written to files, logs, stdout, or generated reports.
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" || $# -lt 1 ]]; then
  usage
  exit 0
fi

MANIFEST_ARG="$1"
if [[ ! -f "$MANIFEST_ARG" ]]; then
  echo "ERROR: manifest file not found: $MANIFEST_ARG" >&2
  exit 1
fi
if [[ -z "${DASHSCOPE_API_KEY:-}" ]]; then
  echo "ERROR: DASHSCOPE_API_KEY environment variable is required (not printed or saved)." >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TC_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
REPO_ROOT="$(cd "$TC_DIR/.." && pwd)"

MANIFEST_ABS="$(cd "$(dirname "$MANIFEST_ARG")" && pwd)/$(basename "$MANIFEST_ARG")"
OUT_DIR="${VISION_EVAL_OUT:-$REPO_ROOT/output/image-recognition/real-model-eval}"

export VISION_EVAL_RUN=1
export VISION_EVAL_MANIFEST="$MANIFEST_ABS"
export VISION_EVAL_OUT="$OUT_DIR"

echo "Running real vision model evaluation..."
echo "  manifest: $VISION_EVAL_MANIFEST"
echo "  out_dir:  $VISION_EVAL_OUT"

cd "$TC_DIR"
go test ./internal/recognitionprovider -run '^TestEvalRealVisionModel$' -v -count=1
