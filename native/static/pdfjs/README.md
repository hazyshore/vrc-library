# PDF.js

The document viewer loads the pinned `pdfjs-dist@6.5.438` legacy display and worker builds.
The Apache 2.0 license and notices for the CMaps, fonts and image decoders are in the versioned directory.
[Mozilla PDF.js release](https://github.com/mozilla/pdf.js/releases/tag/v6.5.438)

To update, use `npm pack pdfjs-dist@<version> --ignore-scripts`, check the tarball against npm's
`dist.integrity`, and copy `legacy/build/pdf.min.mjs`, `legacy/build/pdf.worker.min.mjs`,
`LICENSE`, `cmaps`, `standard_fonts`, `iccs`, and `wasm` into the new version directory.
Omit QuickJS assets, which this read-only viewer does not load. Update the pinned module path in `document-view.js`.
