The fixtures in `../conformance` were generated with the control plane's Python engine, which is
the reference. Each script takes the path of the control plane's `control_plane/src` first:

    git -C <incentru> archive origin/main control_plane/src | tar -x -C /tmp/cp
    <incentru>/control_plane/.venv/bin/python -I gen_values.py /tmp/cp/control_plane/src ../conformance

`gen_values.py` writes `value_resolution/stringify.json` and `branching/loop.json`, `gen_tr.py`
writes the file named second (`value_resolution/transforms_unicode.json`), and `gen_dataops.py` and
`gen_outputs.py` write `dataops/core.json` and `outputs/core.json` under the directory named second. A case with a `node` object is
one where cel-go follows the CEL spec and cel-python does not; its `note` says how they differ.
