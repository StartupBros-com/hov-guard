// Asks hov-guard's own checker about a command, in a browser or in Node: the program built for
// GOOS=js, Go's wasm_exec.js, and the files of the machine as build.sh wrote them down.
// It can only answer. Nothing runs, and nothing can be written.
const failed = (code) => Object.assign(new Error(code), { code });

/** The files as Go's runtime asks for them, read only. */
function disk(files) {
  const all = new Map(files.map(({ path, ...file }) => [path, file]));
  const inside = new Map();
  for (const path of all.keys()) {
    if (path === '/') continue;
    const at = path.lastIndexOf('/');
    const folder = path.slice(0, at) || '/';
    if (!inside.has(folder)) inside.set(folder, []);
    inside.get(folder).push(path.slice(at + 1));
  }
  const text = new TextEncoder();
  // The file a path leads to, with every link in it followed, or only those before its last name.
  const find = (path, last = true, depth = 0) => {
    if (depth > 20) return undefined;
    const parts = path.split('/').filter((part) => part !== '' && part !== '.');
    let at = '/';
    for (const [i, part] of parts.entries()) {
      if (part === '..') {
        at = at.slice(0, at.lastIndexOf('/')) || '/';
        continue;
      }
      const next = at === '/' ? `/${part}` : `${at}/${part}`;
      const file = all.get(next);
      if (!file) return undefined;
      if (file.link === undefined || (!last && i === parts.length - 1)) at = next;
      else {
        const to = find(file.link.startsWith('/') ? file.link : `${at}/${file.link}`, true, depth + 1);
        if (to === undefined) return undefined;
        at = to;
      }
    }
    return at;
  };
  const ids = new Map([...all.keys()].map((path, i) => [path, i + 1]));
  const about = (path) => {
    const file = all.get(path);
    const size = file.program ? 1 << 20 : text.encode(file.link ?? file.text ?? '').length;
    return {
      dev: 1, ino: ids.get(path), mode: file.mode, nlink: 1, uid: file.owner, gid: file.owner, rdev: 0,
      size, blksize: 4096, blocks: Math.ceil(size / 512), atimeMs: 1.79e12, mtimeMs: 1.79e12, ctimeMs: 1.79e12,
      isDirectory: () => (file.mode & 0o170000) === 0o40000,
    };
  };
  return { all, inside, find, about, text };
}

/**
 * What hov-guard's hook answers to an event, as text: nothing, or one JSON object.
 * `scope` is where Go looks for fs, process and path: a worker's own global.
 */
export async function ask({ module, Go, files, event, scope = globalThis }) {
  const { all, inside, find, about, text } = disk(files);
  const input = text.encode(JSON.stringify(event));
  const said = new TextDecoder();
  const open = new Map();
  let cwd = event.cwd;
  let out = '';
  let read = 0;
  let next = 10;
  const whole = (path) => (path.startsWith('/') ? path : `${cwd}/${path}`);
  const look = (last) => (path, done) => {
    const at = find(whole(path), last);
    return at === undefined ? done(failed('ENOENT')) : done(null, about(at));
  };
  const fs = {
    constants: { O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_TRUNC: 512, O_APPEND: 1024, O_EXCL: 128, O_DIRECTORY: 65536 },
    writeSync: (fd, bytes) => {
      if (fd === 1) out += said.decode(bytes, { stream: true });
      return bytes.length;
    },
    write: (fd, bytes, offset, length, position, done) => done(null, fs.writeSync(fd, bytes.subarray(offset, offset + length))),
    open: (path, flags, mode, done) => {
      const at = find(whole(path));
      if (flags & 3) return done(failed(at === undefined ? 'ENOENT' : 'EROFS'));
      if (at === undefined) return done(failed('ENOENT'));
      open.set(next, { path: at, position: 0 });
      return done(null, next++);
    },
    close: (fd, done) => done(open.delete(fd) ? null : failed('EBADF')),
    read: (fd, buffer, offset, length, position, done) => {
      if (fd === 0) {
        const part = input.subarray(read, read + length);
        buffer.set(part, offset);
        read += part.length;
        return done(null, part.length);
      }
      const file = open.get(fd);
      if (!file) return done(failed('EBADF'));
      if (about(file.path).isDirectory()) return done(failed('EISDIR'));
      const from = position ?? file.position;
      const part = text.encode(all.get(file.path).text ?? '').subarray(from, from + length);
      buffer.set(part, offset);
      if (position === null || position === undefined) file.position += part.length;
      return done(null, part.length);
    },
    stat: look(true),
    lstat: look(false),
    fstat: (fd, done) => (open.has(fd) ? done(null, about(open.get(fd).path)) : done(null, { ...about('/'), mode: 0o10600, isDirectory: () => false })),
    readdir: (path, done) => {
      const at = find(whole(path));
      if (at === undefined) return done(failed('ENOENT'));
      return about(at).isDirectory() ? done(null, inside.get(at) ?? []) : done(failed('ENOTDIR'));
    },
    readlink: (path, done) => {
      const at = find(whole(path), false);
      if (at === undefined) return done(failed('ENOENT'));
      const { link } = all.get(at);
      return link === undefined ? done(failed('EINVAL')) : done(null, link);
    },
    fsync: (fd, done) => done(null),
  };
  for (const name of ['chmod', 'chown', 'fchmod', 'fchown', 'ftruncate', 'lchown', 'link', 'mkdir', 'rename', 'rmdir', 'symlink', 'truncate', 'unlink', 'utimes']) {
    fs[name] = (...given) => given.at(-1)(failed('EROFS'));
  }
  scope.fs = fs;
  scope.process = {
    getuid: () => 1000, getgid: () => 1000, geteuid: () => 1000, getegid: () => 1000, getgroups: () => [1000],
    pid: 2, ppid: 1, umask: () => 0o22, cwd: () => cwd,
    chdir: (path) => {
      cwd = whole(path);
    },
  };
  scope.path = { resolve: (...parts) => parts.reduce((at, part) => (part.startsWith('/') ? part : `${at}/${part}`), cwd) };
  const go = new Go();
  go.argv = ['hov-guard', '--hook'];
  go.env = {
    HOME: '/home/you', USER: 'you', LOGNAME: 'you', LANG: 'C.UTF-8', PATH: '/usr/local/bin:/usr/bin:/bin',
    CLAUDE_PLUGIN_DATA: '/home/you/.claude/plugins/data/hov-guard-hov-guard', CLAUDE_ENV_FILE: '/run/you/sessionstart-hook-1.sh',
  };
  let code = 0;
  go.exit = (given) => {
    code = given;
  };
  await go.run(await WebAssembly.instantiate(module, go.importObject));
  // Go's own timers outlive the program, and each would fail when it went off.
  for (const timer of go._scheduledTimeouts.values()) clearTimeout(timer);
  // One that crashed has said nothing, which would read as a command that may run.
  if (code !== 0) throw new Error(`hov-guard stopped with ${code}`);
  return out;
}
