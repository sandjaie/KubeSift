#!/usr/bin/env python3
"""Prepare the private Phase 2A.5 direct build. Never edit shipped sources."""
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
RUN = ROOT / ".superpowers/sdd/2026-12-18-phase-2a5-sift-evaluation"
AI = ROOT / "internal/ai"


def replace_once(source, anchor, replacement):
    if source.count(anchor) != 1:
        raise ValueError("Sift overlay anchor drift: " + anchor)
    return source.replace(anchor, replacement)


def generate():
    if len(sys.argv) != 2 or Path(sys.argv[1]).resolve() != RUN or RUN.resolve() != RUN:
        raise SystemExit("Use the private plan workspace")
    os.umask(0o077)
    RUN.mkdir(exist_ok=True, parents=True)
    RUN.chmod(0o700)
    overlay = RUN / "overlay.json"
    overlay.unlink(missing_ok=True)
    changes = {
        "provider.go": ('body := wire{"model": r.Model, "stream": true}',
                        '\nif err := evaluationOptions(ep, body); err != nil { return prepared{}, err }'),
        "agent_run.go": ("w.a.s.round(w.ctx, b, p, key, mode, nil)", None),
        "chat_transport.go": ("err := s.streamWith(ctx, b, p, key, func(r io.Reader) error {", None),
    }
    files = {}
    for name, (anchor, extra) in changes.items():
        src = (AI / name).read_text()
        if name == "agent_run.go":
            updated = anchor.replace("w.ctx", "withEvalTarget(withEvalDepth(w.ctx, l.depth), b.identity, w.q.Scope)")
        elif name == "chat_transport.go":
            updated = """ticket, blocked := reserveRound(ctx, p, mode)
            if blocked != nil { return modelReply{}, blocked }
            """ + anchor
            tail = "return e\n\t})\n\tif err != nil {"
            src = replace_once(src, tail, """return e
            })
            if e := finishRound(ticket, out, err); e != nil { return modelReply{}, e }
            if err != nil {""")
        else:
            updated = anchor + extra
        files[name] = replace_once(src, anchor, updated)

    for name in ("guard.go", "guard_test.go"):
        if (AI / name).exists():
            raise ValueError("Overlay would shadow a real source")
        src = (ROOT / "tests/sifteval/overlay" / (name + ".in")).read_text()
        files[name] = src.replace('"@RUN@"', json.dumps(str(RUN)))
    for name, src in files.items():
        path = RUN / name
        path.write_text(src)
        subprocess.run(["gofmt", "-w", path], check=True)
    overlay.write_text(json.dumps({"Replace": {str(AI / n): str(RUN / n) for n in files}}))


if __name__ == "__main__":
    generate()
