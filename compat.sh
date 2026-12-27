#!/bin/bash
#
# Tests sheet4win with the workbooks of the test suite of Apache POI:
#
#   ./compat.sh             # download the files (once) and run the test
#   ./compat.sh -update     # the same, and write the known differences again
#
# The files (about 100 MB, Apache License 2.0) are kept in compat/poi, which
# is not in git. The commit is pinned, so that the known differences in
# internal/compat/testdata/poi.txt stay valid; run with -update after
# changing it.
set -e
cd "$(dirname "$0")"

commit=6776fd3a34045d7cb1b2f9539b34ef9dccddbc59
dir=compat/poi

if [ "$(git -C $dir rev-parse --verify -q HEAD 2>/dev/null)" != $commit ] || [ ! -d $dir/test-data/spreadsheet ]; then
	echo "downloading the workbooks of Apache POI"
	mkdir -p $dir
	git init -q $dir
	git -C $dir sparse-checkout set --no-cone /test-data/spreadsheet/ /LICENSE /NOTICE
	git -C $dir fetch -q --depth 1 --filter=blob:none https://github.com/apache/poi $commit
	git -C $dir config remote.origin.url https://github.com/apache/poi
	git -C $dir config remote.origin.promisor true
	git -C $dir config remote.origin.partialclonefilter blob:none
	git -C $dir checkout -q --detach $commit
fi

go test -count=1 -parallel 4 ./internal/compat "$@"
