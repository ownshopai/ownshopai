// JNI glue for the Android engine (engine_android.go): the methods of com.deemwar.ownshop.Engine.
#include <jni.h>
#include <stdlib.h>
#include <string.h>
#include "_cgo_export.h"

#include <android/log.h>

void ownshop_logcat(const char *line) { __android_log_write(ANDROID_LOG_INFO, "OwnShop", line); }

static JavaVM *vm;
static jclass engineClass;
static jmethodID onBusy;

// JNI_OnLoad runs inside System.load, on a thread whose class loader knows the app's classes.
JNIEXPORT jint JNI_OnLoad(JavaVM *v, void *reserved) {
	JNIEnv *env;
	vm = v;
	if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) return JNI_ERR;
	jclass c = (*env)->FindClass(env, "com/deemwar/ownshop/Engine");
	if (c != NULL) {
		engineClass = (*env)->NewGlobalRef(env, c);
		onBusy = (*env)->GetStaticMethodID(env, c, "onBusy", "(Z)V");
	}
	if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
	return JNI_VERSION_1_6;
}

// ownshop_busy tells the app a reply started (1) or all replies ended (0): it holds a wake lock meanwhile.
void ownshop_busy(int on) {
	if (vm == NULL || engineClass == NULL || onBusy == NULL) return;
	JNIEnv *env;
	int attached = 0;
	if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
		if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return;
		attached = 1;
	}
	(*env)->CallStaticVoidMethod(env, engineClass, onBusy, on ? JNI_TRUE : JNI_FALSE);
	if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
	if (attached) (*vm)->DetachCurrentThread(vm);
}

static jstring take(JNIEnv *env, char *s) {
	jstring j = (*env)->NewStringUTF(env, s);
	free(s);
	return j;
}

static char *dup(JNIEnv *env, jstring s) {
	if (s == NULL) return NULL;
	const char *c = (*env)->GetStringUTFChars(env, s, NULL);
	size_t n = strlen(c);
	char *out = malloc(n + 1);
	memcpy(out, c, n + 1);
	(*env)->ReleaseStringUTFChars(env, s, c);
	return out;
}

JNIEXPORT jstring JNICALL Java_com_deemwar_ownshop_Engine_start(JNIEnv *env, jclass cls, jstring data, jstring helpers, jstring models) {
	char *d = dup(env, data), *h = dup(env, helpers), *m = dup(env, models);
	char *r = OwnshopStart(d ? d : "", h ? h : "", m ? m : "");
	free(d); free(h); free(m);
	return take(env, r);
}

JNIEXPORT void JNICALL Java_com_deemwar_ownshop_Engine_stop(JNIEnv *env, jclass cls) { OwnshopStop(); }

JNIEXPORT jstring JNICALL Java_com_deemwar_ownshop_Engine_version(JNIEnv *env, jclass cls) { return take(env, OwnshopVersion()); }
