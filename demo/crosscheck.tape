# Records `crosscheck demo` for the README. From the repository root:
#
#   make build && vhs demo/crosscheck.tape && cp demo/out/crosscheck.gif docs/crosscheck.gif
#
# VHS needs ttyd and ffmpeg; see https://github.com/charmbracelet/vhs.
# The large font keeps the text readable once GitHub scales the GIF down.

Output demo/out/crosscheck.gif

Set Shell "bash"
Set FontSize 24
Set Width 1424
Set Height 600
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

# The tour takes about 25 seconds and ends with "Demo finished." The
# recording stops a few seconds later, on the finished dashboard.
Sleep 29s
