#include <errno.h>
#include <sys/socket.h>
#include <sys/types.h>

#define CTRL_FD 3

// returns message length, 0 if the peer closed, -1 on error
ssize_t ReadFromHost(void *buf, size_t len) {
  ssize_t n;
  do {
    n = recv(CTRL_FD, buf, len, MSG_TRUNC); // n = real message size
  } while (n < 0 && errno == EINTR);

  if (n > 0 && (size_t)n > len) {
    errno = EMSGSIZE; // didn't fit
    return -1;
  }
  return n;
}

// returns len, or -1 on error
ssize_t SendToHost(const void *msg, size_t len) {
  ssize_t n;
  do {
    n = send(CTRL_FD, msg, len, MSG_NOSIGNAL); // no SIGPIPE if peer is gone
  } while (n < 0 && errno == EINTR);
  return n;
}

/*
  log functions.
  it is to send errors  and respons messages to host.
*/
