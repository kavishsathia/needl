"""Puts needl in front of the language servers that jupyter-lsp starts.

JupyterLab talks to one server per language, so needl runs that server itself and
adds its notes to what the server says.
"""

import shlex
import shutil
import sys
from pathlib import Path

# Languages that get notes even if no language server is installed for them.
LANGUAGES = {"python": "text/x-python", "r": "text/x-rsrc", "julia": "text/x-julia"}


def _jupyter_server_extension_points():
    return [{"module": "needl_jupyter"}]


def _link_jupyter_server_extension(app):
    # Linking comes before jupyter-lsp reads its configuration.
    needl = shutil.which("needl")
    if not needl:
        app.log.warning("needl isn't on the PATH of JupyterLab, so there are no notes")
        return
    app.config.LanguageServerManager.language_servers = with_needl(needl, found(app))


def _load_jupyter_server_extension(app):
    pass


def found(app):
    """The servers jupyter-lsp would start by itself."""
    from jupyter_lsp import LanguageServerManager

    manager = LanguageServerManager(parent=app)
    manager.init_language_servers()
    return manager.language_servers


def with_needl(needl, servers):
    out, seen = {}, set()
    for key, spec in servers.items():
        seen.update(name.lower() for name in spec["languages"])
        if Path(spec["argv"][0]).stem != "needl":  # unless it is there already
            argv = [needl, "lsp", "--links", "hash", "--with", join(spec["argv"])]
            spec = dict(spec, argv=argv)
        out[key] = spec
    alone = {k: v for k, v in LANGUAGES.items() if k not in seen}
    if alone:
        out["needl"] = {
            "version": 2,
            "display_name": "needl",
            "argv": [needl, "lsp", "--links", "hash"],
            "languages": list(alone),
            "mime_types": list(alone.values()),
            "requires_documents_on_disk": False,
        }
    return out


def join(argv):
    if sys.platform == "win32":
        import subprocess

        return subprocess.list2cmdline(argv)
    return shlex.join(argv)
