"""Guard the production/acceptance image boundary for the camera agent."""

from pathlib import Path
import unittest


ROOT = Path(__file__).resolve().parents[2]


def assert_image_boundary(dockerfile, acceptance_compose, production_compose):
    _, production_and_remainder = dockerfile.split(
        " AS production", maxsplit=1
    )
    production, remainder = production_and_remainder.split("FROM production AS acceptance", maxsplit=1)
    acceptance, default = remainder.split("FROM production AS default", maxsplit=1)

    assert "FROM mwader/static-ffmpeg@sha256:f5d100184884eb3e82b0eb14bb5ebf98da99826ac824989720297fb9ef21c822 AS ffmpeg-source" in dockerfile
    assert "FROM gcr.io/distroless/static-debian13:nonroot@sha256:1bc76f0b74a48a40fc9856f2d412d6dded9c796c5bd36d7a3f4381f24b5f6bd3 AS production" in dockerfile
    assert "COPY --from=build /out/camera-device-agent /camera-device-agent" in production
    assert "ffmpeg" not in production.lower()
    assert "COPY --from=ffmpeg-source /ffmpeg /usr/local/bin/ffmpeg" in acceptance
    assert "COPY --from=ffmpeg-source /doc /usr/share/licenses/ffmpeg" in acceptance
    assert "COPY --from=ffmpeg-source /versions.json /usr/share/licenses/ffmpeg/versions.json" in acceptance
    assert default.strip() == "", "implicit default stage must remain empty and inherit production only"
    assert acceptance_compose.count("target: acceptance") == 2
    assert "target: acceptance" not in production_compose


class CameraDeviceAgentImageTargetTests(unittest.TestCase):
    def test_ffmpeg_is_only_copied_into_acceptance_target(self):
        dockerfile = (ROOT / "Dockerfile.camera-device-agent").read_text(encoding="utf-8")
        acceptance = (ROOT / "docker-compose.odm-emu-acceptance.yml").read_text(encoding="utf-8")
        production = (ROOT / "docker-compose.camera.yml").read_text(encoding="utf-8")
        assert_image_boundary(dockerfile, acceptance, production)

    def test_mutation_detects_ffmpeg_added_to_implicit_default_target(self):
        dockerfile = (ROOT / "Dockerfile.camera-device-agent").read_text(encoding="utf-8")
        acceptance = (ROOT / "docker-compose.odm-emu-acceptance.yml").read_text(encoding="utf-8")
        production = (ROOT / "docker-compose.camera.yml").read_text(encoding="utf-8")
        mutant = dockerfile.replace(
            "FROM production AS default",
            "FROM production AS default\nCOPY --from=ffmpeg-source /ffmpeg /usr/local/bin/ffmpeg",
        )
        with self.assertRaisesRegex(AssertionError, "implicit default stage"):
            assert_image_boundary(mutant, acceptance, production)


if __name__ == "__main__":
    unittest.main()
