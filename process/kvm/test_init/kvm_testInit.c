/* Test /init for the microVM: prints INIT: PASS/FAIL lines, then reboots. */
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/epoll.h>
#include <sys/eventfd.h>
#include <sys/mman.h>
#include <sys/mount.h>
#include <sys/reboot.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/sysmacros.h>
#include <sys/utsname.h>
#include <sys/wait.h>
#include <termios.h>
#include <time.h>
#include <unistd.h>

static int kmsg = -1, failed = 0;
static volatile sig_atomic_t got_signal = 0;
static char kmsg_buf[800];
static size_t kmsg_len = 0;

static void flush_kmsg(void) {
  if (kmsg_len == 0)
    return;
  int fd = kmsg >= 0 ? kmsg : 1;
  (void)write(fd, kmsg_buf, kmsg_len);
  kmsg_len = 0;
}

/* Batch writes so we stay under Linux devkmsg_write's 10-msg/5s ratelimit. */
static void say(const char *fmt, ...) {
  char line[300];
  int prefix = snprintf(line, sizeof line, "INIT: ");
  va_list ap;
  va_start(ap, fmt);
  int body = vsnprintf(line + prefix, sizeof line - prefix - 1, fmt, ap);
  va_end(ap);
  if (body < 0)
    return;
  size_t n = (size_t)prefix + (size_t)body;
  if (n >= sizeof line - 1)
    n = sizeof line - 2;
  line[n++] = '\n';

  if (kmsg_len + n > sizeof kmsg_buf)
    flush_kmsg();
  if (n > sizeof kmsg_buf) {
    int fd = kmsg >= 0 ? kmsg : 1;
    (void)write(fd, line, n);
    return;
  }
  memcpy(kmsg_buf + kmsg_len, line, n);
  kmsg_len += n;
}

static void check(const char *name, int ok) {
  if (ok) {
    say("PASS %s", name);
  } else {
    say("FAIL %s (errno: %s)", name, strerror(errno));
    failed++;
  }
}

static int mount_fs(const char *type, const char *dir) {
  mkdir(dir, 0755);
  return mount(type, dir, type, 0, NULL) == 0 || errno == EBUSY;
}

static int file_roundtrip(void) {
  char buf[8] = {0};
  int fd = open("/test.txt", O_CREAT | O_RDWR | O_TRUNC, 0644);
  if (fd < 0)
    return 0;
  int ok = write(fd, "hello", 5) == 5 && lseek(fd, 0, SEEK_SET) == 0 &&
           read(fd, buf, 5) == 5 && strcmp(buf, "hello") == 0;
  close(fd);
  unlink("/test.txt");
  return ok;
}

static int memory_test(size_t size) {
  unsigned char *p = malloc(size);
  if (!p)
    return 0;
  memset(p, 0xa5, size);
  int ok = p[0] == 0xa5 && p[size - 1] == 0xa5;
  free(p);
  return ok;
}

static int fork_test(void) {
  int status = 0;
  pid_t pid = fork();
  if (pid == 0)
    _exit(7);
  return pid > 0 && waitpid(pid, &status, 0) == pid && WIFEXITED(status) &&
         WEXITSTATUS(status) == 7;
}

static int sleep_test(void) {
  struct timespec d = {0, 100 * 1000 * 1000}; /* 100 ms */
  return nanosleep(&d, NULL) == 0; /* hangs here if timer IRQs are broken */
}

static int clock_test(void) {
  struct timespec a, b;
  if (clock_gettime(CLOCK_MONOTONIC, &a) != 0)
    return 0;
  struct timespec d = {0, 10 * 1000 * 1000}; /* 10 ms */
  if (nanosleep(&d, NULL) != 0)
    return 0;
  if (clock_gettime(CLOCK_MONOTONIC, &b) != 0)
    return 0;
  return b.tv_sec > a.tv_sec || (b.tv_sec == a.tv_sec && b.tv_nsec > a.tv_nsec);
}

static void on_usr1(int sig) {
  (void)sig;
  got_signal = 1;
}

static int signal_test(void) {
  got_signal = 0;
  struct sigaction sa;
  memset(&sa, 0, sizeof sa);
  sa.sa_handler = on_usr1;
  if (sigaction(SIGUSR1, &sa, NULL) != 0)
    return 0;
  if (kill(getpid(), SIGUSR1) != 0)
    return 0;
  return got_signal == 1;
}

static int mmap_test(void) {
  size_t sz = 4096;
  unsigned char *p = mmap(NULL, sz, PROT_READ | PROT_WRITE,
                          MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
  if (p == MAP_FAILED)
    return 0;
  p[0] = 0x5a;
  p[sz - 1] = 0xa5;
  int ok = p[0] == 0x5a && p[sz - 1] == 0xa5;
  if (munmap(p, sz) != 0)
    return 0;
  return ok;
}

static int pipe_test(void) {
  int fds[2];
  char buf[4] = {0};
  if (pipe(fds) != 0)
    return 0;
  int ok = write(fds[1], "ok!", 3) == 3 && read(fds[0], buf, 3) == 3 &&
           strcmp(buf, "ok!") == 0;
  close(fds[0]);
  close(fds[1]);
  return ok;
}

static int fd_open_close(int fd) {
  if (fd < 0)
    return 0;
  close(fd);
  return 1;
}

static int chardev_test(const char *path, int maj, int min, int flags) {
  if (mknod(path, S_IFCHR | 0666, makedev(maj, min)) != 0 && errno != EEXIST)
    return 0;
  return fd_open_close(open(path, flags));
}

static int memfd_test(void) {
  return fd_open_close(memfd_create("test", 0));
}

static int epoll_test(void) {
  return fd_open_close(epoll_create1(0));
}

static int eventfd_test(void) {
  return fd_open_close(eventfd(0, 0));
}

static int socket_test(int domain) {
  return fd_open_close(socket(domain, SOCK_STREAM, 0));
}

static void list_dir(const char *path) {
  DIR *d = opendir(path);
  if (!d) {
    say("DIR %s failed (errno: %s)", path, strerror(errno));
    return;
  }
  char out[220];
  size_t pos = 0;
  struct dirent *de;
  while ((de = readdir(d)) != NULL) {
    if (strcmp(de->d_name, ".") == 0 || strcmp(de->d_name, "..") == 0)
      continue;
    int w = snprintf(out + pos, sizeof out - pos, "%s%s", pos ? " " : "", de->d_name);
    if (w < 0 || (size_t)w >= sizeof out - pos)
      break;
    pos += (size_t)w;
  }
  closedir(d);
  say("DIR %s: %s", path, pos ? out : "(empty)");
}

static void dump_meminfo(void) {
  FILE *f = fopen("/proc/meminfo", "r");
  if (!f) {
    say("MEM /proc/meminfo failed (errno: %s)", strerror(errno));
    return;
  }
  char line[128];
  int shown = 0;
  while (fgets(line, sizeof line, f) && shown < 3) {
    size_t l = strlen(line);
    if (l > 0 && line[l - 1] == '\n')
      line[l - 1] = '\0';
    say("MEM %s", line);
    shown++;
  }
  fclose(f);
}

static void dump_filesystems(void) {
  int fd = open("/proc/filesystems", O_RDONLY);
  if (fd < 0)
    return;
  char buf[512];
  ssize_t n = read(fd, buf, sizeof buf - 1);
  close(fd);
  if (n <= 0)
    return;
  buf[n] = '\0';
  for (ssize_t i = 0; i < n; i++) {
    if (buf[i] == '\n' || buf[i] == '\t')
      buf[i] = ' ';
  }
  say("filesystems: %s", buf);
}

int main(void) {
  mkdir("/dev", 0755);
  mknod("/dev/kmsg", S_IFCHR | 0600, makedev(1, 11));
  kmsg = open("/dev/kmsg", O_WRONLY);
  say("started, pid %d", getpid());

  struct utsname u;
  if (uname(&u) == 0)
    say("uname: %s %s %s", u.sysname, u.release, u.machine);

  /* Core kernel checks */
  check("running as pid 1", getpid() == 1);
  check("file write and read", file_roundtrip());
  check("allocate 32 MB", memory_test(32u << 20));
  check("mmap anonymous", mmap_test());
  check("fork and wait", fork_test());
  check("timer sleep", sleep_test());
  check("monotonic clock", clock_test());
  check("signal delivery", signal_test());
  check("pipe read/write", pipe_test());

  /* Runtime syscalls (needed by Go/containers) */
  check("epoll_create1 (CONFIG_EPOLL)", epoll_test());
  check("eventfd (CONFIG_EVENTFD)", eventfd_test());
  check("memfd_create (CONFIG_MEMFD_CREATE)", memfd_test());

  /* Filesystems */
  int proc_ok = mount_fs("proc", "/proc");
  check("mount proc (CONFIG_PROC_FS)", proc_ok);
  int sys_ok = mount_fs("sysfs", "/sys");
  check("mount sysfs (CONFIG_SYSFS)", sys_ok);
  check("mount devtmpfs (CONFIG_DEVTMPFS)", mount_fs("devtmpfs", "/dev"));
  check("mount tmpfs (CONFIG_TMPFS)", mount_fs("tmpfs", "/tmp"));
  check("mount devpts (CONFIG_UNIX98_PTYS)", mount_fs("devpts", "/dev/pts"));
  if (proc_ok) {
    dump_filesystems();
    dump_meminfo();
    list_dir("/proc");
  }
  list_dir("/dev");
  if (sys_ok)
    list_dir("/sys");

  /* Core char devices (probed directly without needing devtmpfs) */
  check("/dev/null (1,3)", chardev_test("/dev/null", 1, 3, O_RDWR));
  check("/dev/zero (1,5)", chardev_test("/dev/zero", 1, 5, O_RDWR));
  check("/dev/urandom (1,9)", chardev_test("/dev/urandom", 1, 9, O_RDONLY));

  /* Networking sockets */
  check("AF_UNIX socket (CONFIG_UNIX)", socket_test(AF_UNIX));
  check("AF_INET socket (CONFIG_INET)", socket_test(AF_INET));

  /* VirtIO / console probes */
  if (sys_ok) {
    check("virtio bus present (CONFIG_VIRTIO)", access("/sys/bus/virtio", F_OK) == 0);
  } else {
    say("SKIP virtio bus check (sysfs not mounted)");
  }
  check("/dev/hvc0 open (CONFIG_VIRTIO_CONSOLE)",
        chardev_test("/dev/hvc0", 229, 0, O_WRONLY | O_NOCTTY));

  /* this one uses the tty driver, so it needs IRQ 4 */
  flush_kmsg();
  const char msg[] = "INIT: console write works\n";
  check("console write", write(1, msg, sizeof msg - 1) == sizeof msg - 1);
  tcdrain(1);

  if (failed)
    say("%d CHECKS FAILED", failed);
  else
    say("ALL PASSED");
  flush_kmsg();

  /* Give printk/tty a moment to drain before reboot=k exits the VM loop */
  struct timespec flush = {0, 50 * 1000 * 1000};
  nanosleep(&flush, NULL);

  if (getpid() == 1)
    reboot(RB_AUTOBOOT); /* reboot=k makes Run return */
  return failed != 0;
}
