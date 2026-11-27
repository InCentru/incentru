# Apache-2.0
# Records demo.gif: `vhs docs/demo/demo.tape`, with incentru on PATH.
Output docs/demo/demo.gif
Set Shell bash
Set FontSize 16
Set Width 1100
Set Height 620
Set Padding 20
Set TypingSpeed 45ms
Set Theme "Dracula"

Hide
Type "export PATH=/tmp/rbin:$PATH INCENTRU_STATE_DIR=$(mktemp -d) INCENTRU_LOCKS_FILE=$(mktemp) PS1='$ ' && echo '{}' > $INCENTRU_LOCKS_FILE && clear" Enter
Show

Type "incentru demo > demo.log 2>&1 &" Enter
Sleep 2s
Type "head -4 demo.log" Enter
Sleep 3s
Type "# An AI tool asks who has no manager. This is the answer it gets:" Enter
Type "docs/demo/ask.sh" Enter
Sleep 6s
Type "# Real names and addresses stay here. This is what the directory received:" Enter
Type "grep search demo.log | tail -1 | cut -c1-110" Enter
Sleep 5s
Hide
Type "kill %1; rm -f demo.log" Enter
