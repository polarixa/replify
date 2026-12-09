package replify_test

import (
	"fmt"
	"net/http/httptest"

	"github.com/polarixa/replify"
)

func ExampleAcquire() {
	w := replify.Acquire()
	defer w.Release() // give the wrapper back once the response is written

	rec := httptest.NewRecorder()
	w.OK().WithMessage("Success").WithBody(map[string]string{"id": "1"}).Write(rec)
	fmt.Println(rec.Code, w.Message())
	// Output: 200 Success
}

func ExampleAcquire_autoRelease() {
	rec := httptest.NewRecorder()

	// The wrapper is released when Write returns. Write then returns a small result that carries
	// the outcome, so check that, and do not use the wrapper any more.
	res := replify.Acquire().OK().WithMessage("Success").WithBody("hello").AutoRelease().Write(rec)
	fmt.Println(rec.Code, res.IsError(), res.Message())
	// Output: 200 false Success
}
