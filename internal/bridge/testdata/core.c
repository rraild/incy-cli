// Offline ABI fixture for Linux and macOS. No sockets or Desktop data.
#include <stdlib.h>
#include <string.h>

static int initialized, assets, running, strings;
static char *result(const char *text) {
    ++strings;
    return strdup(text);
}

void IncycoreInitMemory(void) { ++initialized; }
void IncycoreFreeString(char *p) { --strings; free(p); }
char *IncycoreVersion(void) {
    return result(initialized == 1 && !strings ? "fixture" : "bad state");
}
void IncycoreSetAssetsPath(const char *path) { assets = !strcmp(path, "geo files"); }
int IncycoreXrayIsRunning(void) { return running; }
char *IncycoreXrayStart(const char *cfg) {
    if (!assets || strcmp(cfg, "{}")) return result("bad config");
    running = 1;
    return NULL;
}
char *IncycoreXrayStop(void) { running = 0; return NULL; }
char *IncycorePingProxy(int sec, const char *addr, const char *url, long long *ms) {
    if (sec != 3 || strcmp(addr, "localhost") || strcmp(url, "test")) return result("bad proxy");
    *ms = 21;
    return NULL;
}
char *IncycorePingConfig(const char *cfg, int sec, const char *url, const char *addr, long long *ms) {
    if (strcmp(cfg, "{}") || sec != 5 || strcmp(url, "test") || *addr) return result("bad ping");
    *ms = 42;
    return NULL;
}
