# Press shots: records a real Claude Code session against Clearlook, every byte it draws.
#
#   python3 scripts/press/session.py <mcp.json> [out.raw]
#
# mcp.json points Claude Code at a Clearlook MCP server with a read key, for example
#   {"mcpServers":{"clearlook":{"type":"http","url":"http://localhost:8240/mcp",
#     "headers":{"Authorization":"Bearer <key>"}}}}
# The session runs in a fresh folder that holds only a CLAUDE.md naming the project, the way a
# real repository would. Nothing is typed for Claude except the question (and "trust this folder").
import os, pty, re, select, signal, struct, sys, tempfile, time, fcntl, termios

cfg = os.path.abspath(sys.argv[1])
out = os.path.abspath(sys.argv[2] if len(sys.argv) > 2 else os.path.join(os.path.dirname(__file__), '.out', 'session.raw'))
question = os.environ.get('PRESS_QUESTION', 'Did my last deploy break anything?')
COLS, ROWS = 60, 140  # terminal.mjs draws the same size; narrow, so the answer can be drawn large

cwd = tempfile.mkdtemp(prefix='tandem-')
open(os.path.join(cwd, 'CLAUDE.md'), 'w').write(
    '# Tandem\n\nThe Tandem web app (tandem.example), deployed on Vercel from main.\n'
    'Production analytics, errors, releases and uptime are in Clearlook, project "demo".\n')

pid, fd = pty.fork()
if pid == 0:
    os.chdir(cwd)
    for k in list(os.environ):  # a clean session, not a child of the one running this script
        if k == 'CLAUDECODE' or k.startswith('CLAUDE_CODE_'):
            del os.environ[k]
    os.environ.update(TERM='xterm-256color', COLORTERM='truecolor')
    os.execvp('claude', ['claude', '--mcp-config', cfg, '--strict-mcp-config', '--allowedTools', 'mcp__clearlook', '--', question])
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', ROWS, COLS, 0, 0))

buf, start, last, trusted = bytearray(), time.time(), time.time(), False
while time.time() - start < 600:
    if select.select([fd], [], [], 1.0)[0]:
        try:
            chunk = os.read(fd, 65536)
        except OSError:
            break
        if not chunk:
            break
        buf += chunk
        last = time.time()
        plain = re.sub(r'\x1b\[[0-9;?>]*[a-zA-Z]|\x1b\][^\x07]*\x07', '', buf[-20000:].decode('utf-8', 'ignore')).replace(' ', '').lower()
        if not trusted and 'itrustthisfolder' in plain:
            time.sleep(0.8); os.write(fd, b'\x1b[B'); time.sleep(0.4); os.write(fd, b'\r'); trusted = True
    # finished: quiet for 30 s once Clearlook has been called
    if b'clearlook' in buf and time.time() - last > 30:
        break
os.makedirs(os.path.dirname(out), exist_ok=True)
open(out, 'wb').write(bytes(buf))
os.kill(pid, signal.SIGTERM)
print('recorded', len(buf), 'bytes in', int(time.time() - start), 's →', out)
