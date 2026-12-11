from pathlib import Path
import sys

from .config import from_env, load_dotenv
from .service import run


def main():
    root = Path(__file__).resolve().parents[1]
    load_dotenv(root / ".env")
    try:
        config = from_env()
        run(config, root)
    except (RuntimeError, ValueError) as error:
        print("virtual_camera_error {}".format(error), file=sys.stderr, flush=True)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
