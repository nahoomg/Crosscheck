# Records `crosscheck demo` for the README. From the repository root:
#
#   make build && vhs demo/crosscheck.tape && cp demo/out/crosscheck.gif docs/crosscheck.gif
#
# VHS needs ttyd and ffmpeg; see https://github.com/charmbracelet/vhs.

Output demo/out/crosscheck.gif

Set Shell "bash"
Set FontSize 16
Set Width 1200
Set Height 700
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 60ms

# Use the freshly built binary without showing the setup.
Hide
Type "export PATH=$PWD/bin:$PATH && clear"
Enter
Sleep 500ms
Show

Type "crosscheck demo"
Sleep 600ms
Enter

# The tour takes about 30 seconds and ends with "Demo finished."
Sleep 38s
Type "q"
Sleep 1.5s
