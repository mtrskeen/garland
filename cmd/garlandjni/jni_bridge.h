//go:build android

#ifndef GARLAND_JNI_BRIDGE_H
#define GARLAND_JNI_BRIDGE_H

#include <jni.h>
#include <stdint.h>

void garland_jni_init_refs(JNIEnv* env, jobject hostObj);
void garland_jni_release_refs(JNIEnv* env);

const char* garland_get_utf(JNIEnv* env, jstring s);
void        garland_release_utf(JNIEnv* env, jstring s, const char* utf);
jsize       garland_array_len(JNIEnv* env, jbyteArray arr);
void        garland_copy_bytes(JNIEnv* env, jbyteArray arr, jbyte* dst, jsize n);

void  garland_java_on_core_message(const char* json);
char* garland_java_ble_adapter_state(void);
char* garland_java_ble_start_scan(void);
void  garland_java_ble_stop_scan(void);
char* garland_java_ble_connect(const char* mac, int mtu);
void  garland_java_ble_disconnect(const char* mac);
char* garland_java_ble_write(const char* mac, const char* svc, const char* chr, const uint8_t* data, int dataLen, int withResp);
char* garland_java_ble_subscribe(const char* mac, const char* svc, const char* chr);
char* garland_java_ble_read(const char* mac, const char* svc, const char* chr);
char* garland_java_ble_inspect_gatt(const char* mac);

char* garland_java_net_state_json(void);
char* garland_java_net_start_mdns(void);
void  garland_java_net_stop_mdns(void);
char* garland_java_net_connect_ap(const char* ssid, const char* pass);
void  garland_java_net_disconnect_ap(void);
char* garland_java_net_open_settings(const char* url);
char* garland_java_net_share_text(const char* title, const char* text);
char* garland_java_net_install_apk(const char* apkPath);
int64_t garland_java_net_target_wifi_handle(int preferAp);
int64_t garland_java_net_internet_handle(void);
int   garland_bind_sock_network(int fd, int64_t netHandle);
char* garland_resolve_host_for_network(const char* host, int64_t netHandle);
char* garland_java_audio_start(void);
void  garland_java_audio_stop(void);

#endif
