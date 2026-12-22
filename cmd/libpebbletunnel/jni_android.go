//go:build android

package main

/*
#include <jni.h>
#include <stdlib.h>
static const char* jstrToCStr(JNIEnv* env, jstring s) {
	if (s == NULL) return NULL;
	return (*env)->GetStringUTFChars(env, s, NULL);
}
static void releaseJStr(JNIEnv* env, jstring s, const char* cs) {
	if (s != NULL && cs != NULL) (*env)->ReleaseStringUTFChars(env, s, cs);
}
static jstring cStrToJStr(JNIEnv* env, const char* cs) {
	if (cs == NULL) return NULL;
	return (*env)->NewStringUTF(env, cs);
}
*/
import "C"
import "unsafe"

func jniStr(env *C.JNIEnv, js C.jstring) string {
	cs := C.jstrToCStr(env, js)
	if cs == nil {
		return ""
	}
	s := C.GoString(cs)
	C.releaseJStr(env, js, cs)
	return s
}

func retJniStr(env *C.JNIEnv, s string) C.jstring {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	return C.cStrToJStr(env, cs)
}

//export Java_com_jarvislu_pebbleremotedesktop_data_PebbleTunnel_nativeStartTunnel
func Java_com_jarvislu_pebbleremotedesktop_data_PebbleTunnel_nativeStartTunnel(env *C.JNIEnv, obj C.jobject, jLink C.jstring, jToken C.jstring) C.jstring {
	return retJniStr(env, startTunnelJSON(jniStr(env, jLink), jniStr(env, jToken)))
}

//export Java_com_jarvislu_pebbleremotedesktop_data_PebbleTunnel_nativeStopTunnel
func Java_com_jarvislu_pebbleremotedesktop_data_PebbleTunnel_nativeStopTunnel(env *C.JNIEnv, obj C.jobject) {
	stopTunnelInternal()
}
