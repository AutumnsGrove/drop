`parcel.svg` is the master icon: a parcel carried off by a balloon over a town at night, for a file that
goes somewhere for a while. `parcel-maskable.svg` is the same file with a smaller `scale(...)`, so the
balloon and parcel stay inside the central 80% circle; a test holds the two equal apart from that. The
rooftops run past the canvas so the smaller scale still bleeds to the edges.

The files in `web/static/` are rendered from them. After changing the art, run on a Mac:

    ../homelab/scripts/make_icons.sh design/icon/parcel.svg web/static design/icon/parcel-maskable.svg

The night sky is the app's `--ground` and the parcel string is its `--accent`.
