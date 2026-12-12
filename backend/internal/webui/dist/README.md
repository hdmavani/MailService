The built dashboard goes here and is embedded in the maild binary.

    scripts/build.sh            # from the repository root

builds the dashboard (`frontend/`, `npm run build`) and copies `frontend/out/`
into this directory before building maild. Everything here except this file
is ignored by git.
