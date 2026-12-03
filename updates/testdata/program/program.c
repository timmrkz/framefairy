/* A small program built twice, once as it is and once with -DTWO, the way a
   change of code leaves a program: a function more, a line of text changed,
   and every address after them moved. */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static unsigned long hash(const char *s) {
	unsigned long h = 5381;
	while (*s) h = h * 33 + (unsigned char)*s++;
	return h;
}

#ifdef TWO
static int count_words(const char *s) {
	int n = 0, in = 0;
	for (; *s; s++) {
		if (*s == ' ' || *s == '\n') in = 0;
		else if (!in) { in = 1; n++; }
	}
	return n;
}
#endif

static void sort(int *a, int n) {
	for (int i = 1; i < n; i++)
		for (int j = i; j > 0 && a[j - 1] > a[j]; j--) {
			int t = a[j]; a[j] = a[j - 1]; a[j - 1] = t;
		}
}

int main(int argc, char **argv) {
	int a[64];
	for (int i = 0; i < 64; i++) a[i] = (int)(hash(argc > 1 ? argv[1] : "x") >> (i % 13)) % 1000;
	sort(a, 64);
#ifdef TWO
	printf("the words: %d\n", count_words(argc > 1 ? argv[1] : ""));
	printf("the smallest is %d and the largest %d\n", a[0], a[63]);
#else
	printf("smallest %d, largest %d\n", a[0], a[63]);
#endif
	printf("hash %lu\n", hash(argc > 2 ? argv[2] : "y"));
	return strlen(argv[0]) > 1000;
}
