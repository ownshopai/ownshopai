// JNI glue for the Android engine (engine_android.go): the methods of com.deemwar.ownshop.Engine.
#include <jni.h>
#include <stdlib.h>
#include <string.h>
#include "_cgo_export.h"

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
