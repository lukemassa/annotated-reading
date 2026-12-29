package main

import (
	"log"
	"net/http"
)

func main() {
	addr := ":8080"
	handler := http.FileServer(http.Dir("static"))

	log.Printf("Listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, handler))
}
