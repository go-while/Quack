# Package recipes

After the [release workflow](../.github/workflows/release.yml) publishes a release, it updates the website and opens a pull request for these recipes. It starts that pull request's tests itself, because GitHub holds the usual ones for approval, and the pull request merges once they pass. If it doesn't, select **Approve workflows to run** on it. This needs **Allow GitHub Actions to create and approve pull requests** in the repository's Actions settings.

For a release you publish by hand, run the scripts yourself. The checksums aren't public while it is a draft.

```sh
packaging/update.py 0.15.0
packaging/update_site.py 0.15.0 path/to/gh-pages-checkout
```

`update_site.py` changes the versions in `index.html` and the date in `sitemap.xml`. Add new download targets by hand. `update.py` sets the version and checksums in every recipe. If you change anything else in `PKGBUILD`, regenerate `.SRCINFO` on Arch with `makepkg --printsrcinfo > .SRCINFO` and raise `pkgrel`.

Every package has three programs: `quack`, `quack-lsp` for language servers and `quack-ext` for extensions. The two helpers must be beside `quack` or on `PATH`. `package.py` builds an extension with the finished `quack-ext` on each target, so a broken one stops the release.

The AUR recipe copies `quack-ext` only if the archive has it, since releases up to 0.21.0 don't.

## deb and rpm

Every release includes these for x86-64 and ARM64, so there is nothing to publish by hand. `.github/gui/package.py` builds them from `nfpm.yaml` using the same files as the Linux archive. The packages aren't signed.

`test.sh` installs them in clean Ubuntu, Debian, Fedora and openSUSE containers. CI leaves out openSUSE because its mirrors can be slow, so test it by hand after changing `nfpm.yaml`. Name one or more to test only those. Each needs up to 1 GB of disk space while it runs.

```sh
packaging/test.sh dist/quack-linux-amd64 debian-13 fedora
```

## AUR

The package is `quack-editor-bin`, because `quack` on the AUR is an Emacs package. It uses Arch's SDL3 instead of the bundled copy.

Publishing needs an [AUR account](https://aur.archlinux.org/register) with your SSH key. Clone the AUR repository beside this one. The first push creates the package.

```sh
git -c init.defaultBranch=master clone ssh://aur@aur.archlinux.org/quack-editor-bin.git ../quack-editor-bin
cp packaging/aur/PKGBUILD packaging/aur/.SRCINFO ../quack-editor-bin/
cd ../quack-editor-bin
git add PKGBUILD .SRCINFO
git commit -m "Update to 0.15.0"
git push origin master
```

Arch users can then install it with an AUR helper, such as `yay -S quack-editor-bin`.

## Scoop

[QuackEditor/scoop-bucket](https://github.com/QuackEditor/scoop-bucket) serves `scoop/quack.json`. Its Excavator workflow looks for new releases every four hours and updates the version and checksums there. If you change anything else in the manifest, copy it to the bucket's `bucket/quack.json` and push. The bucket's Install workflow then installs it on x64 and ARM64 Windows.

To test the recipe on Windows before publishing it, run `scoop install .\packaging\scoop\quack.json` from this repository.
