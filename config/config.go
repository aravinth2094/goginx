package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/aravinth2094/goginx/handler"
)

func readFileFromLocal(fileLocation string) ([]byte, error) {
	return os.ReadFile(fileLocation)
}

func readFileFromUrl(url string) ([]byte, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func readFile(fileLocation string) ([]byte, error) {
	if fileLocation == "" {
		return nil, nil
	}
	if strings.HasPrefix(fileLocation, "http://") || strings.HasPrefix(fileLocation, "https://") {
		return readFileFromUrl(fileLocation)
	}
	return readFileFromLocal(fileLocation)
}

func ParseConfig(configFileLocation string) (*handler.Configuration, error) {
	conf := &handler.Configuration{
		Listen: ":80",
		Log:    "goginx.log",
	}
	file, err := readFile(configFileLocation)
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal([]byte(file), &conf)
	if err != nil {
		return nil, err
	}
	return conf, nil
}
