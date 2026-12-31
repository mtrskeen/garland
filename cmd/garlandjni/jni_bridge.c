//go:build android

#include "jni_bridge.h"
#include <android/log.h>
#include <android/multinetwork.h>
#include <arpa/inet.h>
#include <errno.h>
#include <netdb.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>

static JavaVM* g_vm = NULL;
static jobject g_host = NULL;

static jmethodID m_onCoreMessage = NULL;
static jmethodID m_bleAdapterState = NULL;
static jmethodID m_bleStartScan = NULL;
static jmethodID m_bleStopScan = NULL;
static jmethodID m_bleConnect = NULL;
static jmethodID m_bleDisconnect = NULL;
static jmethodID m_bleWrite = NULL;
static jmethodID m_bleSubscribe = NULL;
static jmethodID m_bleRead = NULL;
static jmethodID m_bleInspectGatt = NULL;

static jmethodID m_netStateJson = NULL;
static jmethodID m_netStartMdns = NULL;
static jmethodID m_netStopMdns = NULL;
static jmethodID m_netConnectAp = NULL;
static jmethodID m_netDisconnectAp = NULL;
static jmethodID m_netOpenSettings = NULL;
static jmethodID m_netShareText = NULL;
static jmethodID m_netInstallApk = NULL;
static jmethodID m_netTargetWifiHandle = NULL;
static jmethodID m_netInternetHandle = NULL;
static jmethodID m_audioStart = NULL;
static jmethodID m_audioStop = NULL;

static JNIEnv* attach_env(int* didAttach) {
    *didAttach = 0;
    if (g_vm == NULL) return NULL;
    JNIEnv* env = NULL;
    jint res = (*g_vm)->GetEnv(g_vm, (void**)&env, JNI_VERSION_1_6);
    if (res == JNI_EDETACHED) {
        if ((*g_vm)->AttachCurrentThread(g_vm, &env, NULL) != JNI_OK) {
            return NULL;
        }
        *didAttach = 1;
    } else if (res != JNI_OK) {
        return NULL;
    }
    return env;
}

static void detach_env(int didAttach) {
    if (didAttach && g_vm != NULL) {
        (*g_vm)->DetachCurrentThread(g_vm);
    }
}

static char* jstring_to_cstr(JNIEnv* env, jstring jstr) {
    if (jstr == NULL) {
        char* empty = (char*)malloc(1);
        if (empty) empty[0] = '\0';
        return empty;
    }
    const char* utf = (*env)->GetStringUTFChars(env, jstr, NULL);
    if (utf == NULL) {
        (*env)->DeleteLocalRef(env, jstr);
        return NULL;
    }
    size_t len = strlen(utf);
    char* copy = (char*)malloc(len + 1);
    if (copy) {
        memcpy(copy, utf, len + 1);
    }
    (*env)->ReleaseStringUTFChars(env, jstr, utf);
    (*env)->DeleteLocalRef(env, jstr);
    return copy;
}

static void clear_exception(JNIEnv* env) {
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
    }
}

void garland_jni_init_refs(JNIEnv* env, jobject hostObj) {
    (*env)->GetJavaVM(env, &g_vm);
    if (g_host != NULL) {
        (*env)->DeleteGlobalRef(env, g_host);
        g_host = NULL;
    }
    g_host = (*env)->NewGlobalRef(env, hostObj);
    jclass cls = (*env)->GetObjectClass(env, hostObj);

    m_onCoreMessage   = (*env)->GetMethodID(env, cls, "onCoreMessage", "(Ljava/lang/String;)V");
    m_bleAdapterState = (*env)->GetMethodID(env, cls, "bleAdapterState", "()Ljava/lang/String;");
    m_bleStartScan    = (*env)->GetMethodID(env, cls, "bleStartScan", "()Ljava/lang/String;");
    m_bleStopScan     = (*env)->GetMethodID(env, cls, "bleStopScan", "()V");
    m_bleConnect      = (*env)->GetMethodID(env, cls, "bleConnect", "(Ljava/lang/String;I)Ljava/lang/String;");
    m_bleDisconnect   = (*env)->GetMethodID(env, cls, "bleDisconnect", "(Ljava/lang/String;)V");
    m_bleWrite        = (*env)->GetMethodID(env, cls, "bleWrite", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;[BZ)Ljava/lang/String;");
    m_bleSubscribe    = (*env)->GetMethodID(env, cls, "bleSubscribe", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;");
    m_bleRead         = (*env)->GetMethodID(env, cls, "bleRead", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;");
    m_bleInspectGatt  = (*env)->GetMethodID(env, cls, "bleInspectGatt", "(Ljava/lang/String;)Ljava/lang/String;");

    m_netStateJson    = (*env)->GetMethodID(env, cls, "netStateJson", "()Ljava/lang/String;");
    m_netStartMdns    = (*env)->GetMethodID(env, cls, "netStartMdns", "()Ljava/lang/String;");
    m_netStopMdns     = (*env)->GetMethodID(env, cls, "netStopMdns", "()V");
    m_netConnectAp    = (*env)->GetMethodID(env, cls, "netConnectAp", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;");
    m_netDisconnectAp = (*env)->GetMethodID(env, cls, "netDisconnectAp", "()V");
    m_netOpenSettings     = (*env)->GetMethodID(env, cls, "netOpenSettings", "(Ljava/lang/String;)Ljava/lang/String;");
    m_netShareText        = (*env)->GetMethodID(env, cls, "netShareText", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;");
    m_netInstallApk       = (*env)->GetMethodID(env, cls, "netInstallApk", "(Ljava/lang/String;)Ljava/lang/String;");
    m_netTargetWifiHandle = (*env)->GetMethodID(env, cls, "netTargetWifiHandle", "(Z)J");
    m_netInternetHandle   = (*env)->GetMethodID(env, cls, "netInternetHandle", "()J");
    m_audioStart          = (*env)->GetMethodID(env, cls, "audioStart", "()Ljava/lang/String;");
    m_audioStop           = (*env)->GetMethodID(env, cls, "audioStop", "()V");

    (*env)->DeleteLocalRef(env, cls);
}

void garland_jni_release_refs(JNIEnv* env) {
    if (g_host != NULL) {
        (*env)->DeleteGlobalRef(env, g_host);
        g_host = NULL;
    }
}

const char* garland_get_utf(JNIEnv* env, jstring s) {
    if (s == NULL) return NULL;
    return (*env)->GetStringUTFChars(env, s, NULL);
}

void garland_release_utf(JNIEnv* env, jstring s, const char* utf) {
    if (s != NULL && utf != NULL) {
        (*env)->ReleaseStringUTFChars(env, s, utf);
    }
}

jsize garland_array_len(JNIEnv* env, jbyteArray arr) {
    if (arr == NULL) return 0;
    return (*env)->GetArrayLength(env, arr);
}

void garland_copy_bytes(JNIEnv* env, jbyteArray arr, jbyte* dst, jsize n) {
    if (arr != NULL && dst != NULL && n > 0) {
        (*env)->GetByteArrayRegion(env, arr, 0, n, dst);
    }
}

void garland_java_on_core_message(const char* json) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_onCoreMessage) { detach_env(attached); return; }
    jstring j = (*env)->NewStringUTF(env, json ? json : "");
    (*env)->CallVoidMethod(env, g_host, m_onCoreMessage, j);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, j);
    detach_env(attached);
}

static char* call_string_noargs(jmethodID mid) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !mid) { detach_env(attached); return NULL; }
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, mid);
    clear_exception(env);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

static void call_void_noargs(jmethodID mid) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !mid) { detach_env(attached); return; }
    (*env)->CallVoidMethod(env, g_host, mid);
    clear_exception(env);
    detach_env(attached);
}

char* garland_java_ble_adapter_state(void) { return call_string_noargs(m_bleAdapterState); }
char* garland_java_ble_start_scan(void)    { return call_string_noargs(m_bleStartScan); }
void  garland_java_ble_stop_scan(void)     { call_void_noargs(m_bleStopScan); }

char* garland_java_ble_connect(const char* mac, int mtu) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_bleConnect) { detach_env(attached); return NULL; }
    jstring jmac = (*env)->NewStringUTF(env, mac ? mac : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_bleConnect, jmac, (jint)mtu);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jmac);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

void garland_java_ble_disconnect(const char* mac) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_bleDisconnect) { detach_env(attached); return; }
    jstring jmac = (*env)->NewStringUTF(env, mac ? mac : "");
    (*env)->CallVoidMethod(env, g_host, m_bleDisconnect, jmac);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jmac);
    detach_env(attached);
}

char* garland_java_ble_write(const char* mac, const char* svc, const char* chr, const uint8_t* data, int dataLen, int withResp) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_bleWrite) { detach_env(attached); return NULL; }
    jstring jmac = (*env)->NewStringUTF(env, mac ? mac : "");
    jstring jsvc = (*env)->NewStringUTF(env, svc ? svc : "");
    jstring jchr = (*env)->NewStringUTF(env, chr ? chr : "");
    jbyteArray arr = (*env)->NewByteArray(env, dataLen);
    if (dataLen > 0 && data != NULL) {
        (*env)->SetByteArrayRegion(env, arr, 0, dataLen, (const jbyte*)data);
    }
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_bleWrite, jmac, jsvc, jchr, arr, withResp ? JNI_TRUE : JNI_FALSE);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jmac);
    (*env)->DeleteLocalRef(env, jsvc);
    (*env)->DeleteLocalRef(env, jchr);
    (*env)->DeleteLocalRef(env, arr);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

char* garland_java_ble_subscribe(const char* mac, const char* svc, const char* chr) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_bleSubscribe) { detach_env(attached); return NULL; }
    jstring jmac = (*env)->NewStringUTF(env, mac ? mac : "");
    jstring jsvc = (*env)->NewStringUTF(env, svc ? svc : "");
    jstring jchr = (*env)->NewStringUTF(env, chr ? chr : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_bleSubscribe, jmac, jsvc, jchr);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jmac);
    (*env)->DeleteLocalRef(env, jsvc);
    (*env)->DeleteLocalRef(env, jchr);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

char* garland_java_ble_read(const char* mac, const char* svc, const char* chr) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_bleRead) { detach_env(attached); return NULL; }
    jstring jmac = (*env)->NewStringUTF(env, mac ? mac : "");
    jstring jsvc = (*env)->NewStringUTF(env, svc ? svc : "");
    jstring jchr = (*env)->NewStringUTF(env, chr ? chr : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_bleRead, jmac, jsvc, jchr);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jmac);
    (*env)->DeleteLocalRef(env, jsvc);
    (*env)->DeleteLocalRef(env, jchr);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

char* garland_java_ble_inspect_gatt(const char* mac) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_bleInspectGatt) { detach_env(attached); return NULL; }
    jstring jmac = (*env)->NewStringUTF(env, mac ? mac : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_bleInspectGatt, jmac);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jmac);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

char* garland_java_net_state_json(void) { return call_string_noargs(m_netStateJson); }
char* garland_java_net_start_mdns(void) { return call_string_noargs(m_netStartMdns); }
void  garland_java_net_stop_mdns(void)  { call_void_noargs(m_netStopMdns); }

char* garland_java_net_connect_ap(const char* ssid, const char* pass) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_netConnectAp) { detach_env(attached); return NULL; }
    jstring jssid = (*env)->NewStringUTF(env, ssid ? ssid : "");
    jstring jpass = (*env)->NewStringUTF(env, pass ? pass : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_netConnectAp, jssid, jpass);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jssid);
    (*env)->DeleteLocalRef(env, jpass);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

void garland_java_net_disconnect_ap(void) { call_void_noargs(m_netDisconnectAp); }

char* garland_java_net_open_settings(const char* url) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_netOpenSettings) { detach_env(attached); return NULL; }
    jstring jurl = (*env)->NewStringUTF(env, url ? url : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_netOpenSettings, jurl);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jurl);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

char* garland_java_net_share_text(const char* title, const char* text) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_netShareText) { detach_env(attached); return NULL; }
    jstring jtitle = (*env)->NewStringUTF(env, title ? title : "");
    jstring jtext  = (*env)->NewStringUTF(env, text ? text : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_netShareText, jtitle, jtext);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jtitle);
    (*env)->DeleteLocalRef(env, jtext);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

char* garland_java_net_install_apk(const char* apkPath) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_netInstallApk) { detach_env(attached); return NULL; }
    jstring jpath = (*env)->NewStringUTF(env, apkPath ? apkPath : "");
    jstring res = (jstring)(*env)->CallObjectMethod(env, g_host, m_netInstallApk, jpath);
    clear_exception(env);
    (*env)->DeleteLocalRef(env, jpath);
    char* out = jstring_to_cstr(env, res);
    detach_env(attached);
    return out;
}

int64_t garland_java_net_target_wifi_handle(int preferAp) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_netTargetWifiHandle) { detach_env(attached); return 0; }
    jlong h = (*env)->CallLongMethod(env, g_host, m_netTargetWifiHandle, preferAp ? JNI_TRUE : JNI_FALSE);
    clear_exception(env);
    detach_env(attached);
    return (int64_t)h;
}

int64_t garland_java_net_internet_handle(void) {
    int attached = 0;
    JNIEnv* env = attach_env(&attached);
    if (!env || !g_host || !m_netInternetHandle) { detach_env(attached); return 0; }
    jlong h = (*env)->CallLongMethod(env, g_host, m_netInternetHandle);
    clear_exception(env);
    detach_env(attached);
    return (int64_t)h;
}

int garland_bind_sock_network(int fd, int64_t netHandle) {
    if (fd < 0 || netHandle <= 0) {
        return 0;
    }
    int rc = android_setsocknetwork((net_handle_t)netHandle, fd);
    if (rc != 0) {
        __android_log_print(ANDROID_LOG_WARN, "GarlandNet", "android_setsocknetwork(handle=%lld, fd=%d) failed: rc=%d errno=%d", (long long)netHandle, fd, rc, errno);
    }
    return rc;
}

char* garland_resolve_host_for_network(const char* host, int64_t netHandle) {
    if (host == NULL || host[0] == '\0' || netHandle <= 0) {
        return NULL;
    }
    struct addrinfo hints;
    memset(&hints, 0, sizeof(hints));
    hints.ai_family = AF_UNSPEC;
    hints.ai_socktype = SOCK_STREAM;

    struct addrinfo* res = NULL;
    int rc = android_getaddrinfofornetwork((net_handle_t)netHandle, host, NULL, &hints, &res);
    if (rc != 0 || res == NULL) {
        return NULL;
    }

    char buf[INET6_ADDRSTRLEN];
    buf[0] = '\0';
    for (struct addrinfo* p = res; p != NULL; p = p->ai_next) {
        if (p->ai_family == AF_INET) {
            struct sockaddr_in* sa = (struct sockaddr_in*)p->ai_addr;
            if (inet_ntop(AF_INET, &sa->sin_addr, buf, sizeof(buf)) != NULL) {
                break;
            }
        }
    }
    if (buf[0] == '\0') {
        for (struct addrinfo* p = res; p != NULL; p = p->ai_next) {
            if (p->ai_family == AF_INET6) {
                struct sockaddr_in6* sa6 = (struct sockaddr_in6*)p->ai_addr;
                if (inet_ntop(AF_INET6, &sa6->sin6_addr, buf, sizeof(buf)) != NULL) {
                    break;
                }
            }
        }
    }
    freeaddrinfo(res);
    if (buf[0] == '\0') {
        return NULL;
    }
    size_t len = strlen(buf);
    char* copy = (char*)malloc(len + 1);
    if (copy) {
        memcpy(copy, buf, len + 1);
    }
    return copy;
}

char* garland_java_audio_start(void) { return call_string_noargs(m_audioStart); }
void  garland_java_audio_stop(void)  { call_void_noargs(m_audioStop); }
