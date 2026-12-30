# Checking the macOS window by hand

The releases still contain the Wails build for macOS. The build without cgo replaces it once these steps pass on a Mac. The `macOS window` workflow keeps both programs in its `macos-programs` artifact.

1. Download the artifact, then run `chmod +x subman-darwin-arm64` (`-amd64` on an Intel Mac) and `xattr -d com.apple.quarantine subman-darwin-arm64`.
2. Start it with `SUBMAN_DATA=$(mktemp -d) ./subman-darwin-arm64`. A window opens in front with the page, without a flash of another colour.
3. Drag a corner inwards: it stops at 960 by 640. The green button and Control-Command-F enter and leave full screen.
4. Add account, choose Claude: the browser opens the sign-in page. Finish it: the account appears with its meters.
5. Add account, "Use a credential file instead", Browse: the file sheet opens and shows hidden files. Cancel keeps the form as it was. Choosing a file fills in its path.
6. In a text field, try Command-C, -V, -X, -A, and -Z. Right-click shows a menu in a text field and none on empty space.
7. Poll all: the rows update one after another.
8. Switch macOS between light and dark: the page follows.
9. Command-H hides the window and Command-M minimizes it. Command-Q, and separately the red button, end the program.
10. Run `./subman-darwin-arm64 schema`: it prints JSON and opens no window.

Then change the two `build-macos` entries in `release.yml` to `ubuntu-24.04` with `cgo: "0"`, move them into `build`, and remove `publish-macos`.
