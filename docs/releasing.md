# Releasing

Maintainers: add a `## vX.Y.Z` section to [CHANGELOG.md](../CHANGELOG.md), merge, wait for the
tests on `main`, then push the tag `vX.Y.Z`. The release workflow checks that those tests
passed, builds the archives with `scripts/release-build.sh` and publishes them with
`checksums.txt`.

The Homebrew formula needs those checksums, so it follows in a second pull request. Until
it is merged, `brew` keeps installing the previous version:

```sh
v=vX.Y.Z
gh release download "$v" -R 1801-DevTeam/kiu -p checksums.txt -O checksums.txt &&
  scripts/formula.sh "$v" < checksums.txt > Formula/kiu.rb.new &&
  mv Formula/kiu.rb.new Formula/kiu.rb && rm checksums.txt
```

[Back to the README](../README.md)
