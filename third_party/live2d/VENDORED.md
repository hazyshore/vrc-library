# Live2D Cubism SDK for Web

- Version: Cubism 5 SDK for Web R4 (`5-r.4`). Supports the supplied MOC3 version 5 model.
- Official source: https://cubism.live2d.com/sdk-web/bin/CubismSdkForWeb-5-r.4.zip
- SHA-256: `d78904d908bd232b800219e01732e4ea2f0562b5e9f35a2670742a1c16d22942`
- Download page: https://www.live2d.com/en/sdk/download/web/
- Framework source and Core files are unmodified, copied from the official archive. Sample models and demos are not redistributed.
- R4 embeds its shader sources and does not need network shader loading. The bundled fixed model does not require Cubism 5.3 blend modes.
- `scripts/live2d/build.mjs` bundles our wrapper with Framework and places the original minified Core at the start of the generated ES module. The generated file retains license comments. Core remains governed by the proprietary license; it is not MIT or public domain.
- Runtime licenses and model attribution are shipped under `native/static/live2d/`.

The supplied model archive SHA-256 is `3a786f7d75a93295e821ca7dba3fa53143b00dcfa2afac8bc060992dabe9328f`. The user provided it and confirmed authorization. Original art and separation: 神宫凉子; Live2D rigging: 霓虹猫_NeonNeko. Model files and SDK components retain their own licenses.
