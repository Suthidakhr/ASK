#!/usr/bin/env bash
# Record the v1 HTTP contract as JSON fixtures under a frozen clock (Story 1.5, D-073).
#
# Starts the unmodified v1 FastAPI app (../backend) in a throwaway virtualenv with
# "now" frozen at 2026-06-22T03:00:00Z, sends every contract case, and writes one
# JSON file per case to testdata/contract/. Re-running overwrites the fixtures
# with identical content. Run from anywhere: `make fixtures` in backend-go/.
#
# Needs python3.13 (v1 pins pydantic==2.9.2, which does not install on 3.14) and
# network access to PyPI. CI does not run this script.
#
# Environment:
#   PYTHON  interpreter to build the virtualenv with (default: python3.13)
set -euo pipefail

FREEZEGUN_VERSION="1.5.5"

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
module_dir="$(cd "${script_dir}/.." && pwd)"
v1_dir="$(cd "${module_dir}/../backend" && pwd)"
out_dir="${module_dir}/testdata/contract"
python_bin="${PYTHON:-python3.13}"

if ! command -v "${python_bin}" >/dev/null 2>&1; then
  echo "record_v1_fixtures: ${python_bin} not found." >&2
  echo "  v1 pins pydantic==2.9.2, which needs Python 3.13 (the default python3 may be 3.14)." >&2
  echo "  Install it (macOS: brew install python@3.13) or set PYTHON=/path/to/python3.13." >&2
  exit 1
fi
py_version="$("${python_bin}" -c 'import sys; print("%d.%d" % sys.version_info[:2])')"
if [[ "${py_version}" != "3.13" ]]; then
  echo "record_v1_fixtures: ${python_bin} is Python ${py_version}, need 3.13." >&2
  exit 1
fi

if ! command -v curl >/dev/null 2>&1; then
  echo "record_v1_fixtures: curl not found (used to wait for the v1 server)." >&2
  exit 1
fi

tmp_root="${TMPDIR:-/tmp}"
work_dir="$(mktemp -d "${tmp_root%/}/ask-v1-fixtures.XXXXXX")"
server_pid=""

cleanup() {
  local status=$?
  # On any failure show the server log: startup errors and recording failures
  # (wrong status, 500) leave their traceback only there, and work_dir is deleted next.
  if [[ ${status} -ne 0 && -s "${work_dir}/server.log" ]]; then
    echo "record_v1_fixtures: last lines of the v1 server log:" >&2
    tail -n 40 "${work_dir}/server.log" >&2
  fi
  if [[ -n "${server_pid}" ]] && kill -0 "${server_pid}" 2>/dev/null; then
    kill "${server_pid}" 2>/dev/null || true
    wait "${server_pid}" 2>/dev/null || true
  fi
  rm -rf "${work_dir}"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

echo "==> virtualenv in ${work_dir} (deleted on exit)"
"${python_bin}" -m venv "${work_dir}/venv"
venv_py="${work_dir}/venv/bin/python"
"${venv_py}" -m pip install --quiet --disable-pip-version-check \
  -r "${v1_dir}/requirements.txt" "freezegun==${FREEZEGUN_VERSION}"

port="$("${venv_py}" -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')"
base_url="http://127.0.0.1:${port}"

echo "==> starting v1 on ${base_url} with the clock frozen at 2026-06-22T03:00:00Z"
# PYTHONHASHSEED fixes set iteration order (the 405 Allow header joins a set);
# PYTHONDONTWRITEBYTECODE keeps __pycache__ out of the v1 source tree.
env -i PATH="${PATH}" HOME="${HOME}" TZ=UTC \
  PYTHONHASHSEED=0 PYTHONDONTWRITEBYTECODE=1 PYTHONUTF8=1 \
  "${venv_py}" "${script_dir}/v1_frozen_server.py" "${v1_dir}" "${port}" \
  >"${work_dir}/server.log" 2>&1 &
server_pid=$!

# Bounded, proxy-free probe (the recorder's httpx client ignores proxies too).
probe() { curl --silent --fail --noproxy '*' --max-time 2 --output /dev/null "${base_url}/health"; }
for _ in $(seq 1 100); do
  if probe; then
    break
  fi
  if ! kill -0 "${server_pid}" 2>/dev/null; then
    echo "record_v1_fixtures: v1 server exited during startup." >&2
      exit 1
  fi
  sleep 0.2
done
if ! probe; then
  echo "record_v1_fixtures: v1 server did not answer /health within 20 s." >&2
  exit 1
fi
# Something else could own the probed port (bind race); only record from our own server.
if ! kill -0 "${server_pid}" 2>/dev/null; then
  echo "record_v1_fixtures: v1 server is not running (port ${port} taken by another process?)." >&2
  exit 1
fi

echo "==> recording"
staging="${work_dir}/fixtures"
mkdir -p "${staging}"
PYTHONDONTWRITEBYTECODE=1 "${venv_py}" "${script_dir}/record_v1_fixtures.py" "${base_url}" "${staging}"

# AC1: the README's "Recorded with" table must name the freezegun version actually installed.
freezegun_installed="$("${venv_py}" -c 'import importlib.metadata as m; print(m.version("freezegun"))')"
if ! grep -qF "| freezegun | **${freezegun_installed}**" "${out_dir}/README.md"; then
  echo "record_v1_fixtures: installed freezegun ${freezegun_installed} is not the version in testdata/contract/README.md; update the README." >&2
  exit 1
fi

# Replace the fixtures only after the whole run succeeded; README.md stays. Copy first,
# then drop stale cases, so a failed copy never leaves the directory empty.
mkdir -p "${out_dir}"
cp "${staging}"/*.json "${out_dir}/"
for f in "${out_dir}"/*.json; do
  [[ -e "${staging}/$(basename "${f}")" ]] || rm -f "${f}"
done

echo "==> wrote $(find "${out_dir}" -maxdepth 1 -name '*.json' | wc -l | tr -d ' ') fixtures to testdata/contract/"
echo "    freezegun ${freezegun_installed}," \
  "fastapi $("${venv_py}" -c 'import importlib.metadata as m; print(m.version("fastapi"))')," \
  "starlette $("${venv_py}" -c 'import importlib.metadata as m; print(m.version("starlette"))')," \
  "pydantic $("${venv_py}" -c 'import importlib.metadata as m; print(m.version("pydantic"))')"
