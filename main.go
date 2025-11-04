package main

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/disintegration/imaging"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"gopkg.in/yaml.v3"
)

type S3Config struct {
	Endpoint        string `yaml:"endpoint"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
}

func main() {
	// Configure S3 client
	config, err := loadConfig("config.yaml")
	if err != nil {
		log.Fatalf("Failed to load config file: %v", err)
	}

	// Create MinIO client
	client, err := minio.New(config.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(config.AccessKeyID, config.SecretAccessKey, ""),
		Secure: false,
	})
	if err != nil {
		log.Fatalf("Failed to create MinIO client: %v", err)
	}

	// Set up HTTP server
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Parse query parameters
		queryParams := r.URL.Query()
		width := queryParams.Get("w")
		height := queryParams.Get("h")
		quality := queryParams.Get("q")
		format := queryParams.Get("fmt")

		// Extract bucket and object name from URL path
		segments := strings.Split(r.URL.Path, "/")
		if len(segments) < 3 {
			http.Error(w, "Invalid URL", http.StatusBadRequest)
			return
		}
		bucket := segments[1]
		objectName := strings.Join(segments[2:], "/")

		// Fetch the original image from S3
		_, err := client.StatObject(r.Context(), bucket, objectName, minio.StatObjectOptions{})
		if err != nil {
			minioErr := minio.ToErrorResponse(err)
			if minioErr.Code == "VolumeNotFound" || minioErr.Code == "NoSuchBucket" || minioErr.Code == "NoSuchKey" {
				http.Error(w, "Fetch origin image got status code 404", http.StatusNotFound)
				return
			}

			http.Error(w, fmt.Sprintf("Failed to retrieve file metadata: %v", err), http.StatusInternalServerError)
			return
		}

		// Get the object
		object, err := client.GetObject(r.Context(), bucket, objectName, minio.GetObjectOptions{})
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to retrieve file content: %v", err), http.StatusInternalServerError)
			return
		}
		defer object.Close()

		// Decode the image
		img, err := imaging.Decode(object)
		if err != nil {
			http.Error(w, fmt.Sprintf("Image decoding failed: %v", err), http.StatusInternalServerError)
			return
		}

		// Get original image dimensions
		bounds := img.Bounds()
		originalWidth := bounds.Dx()
		originalHeight := bounds.Dy()

		// Resize the image based on query parameters
		var newWidth, newHeight int
		if width == "" && height == "" {
			newWidth = originalWidth
			newHeight = originalHeight
		} else if width != "" && height == "" {
			newWidth = parseInt(width)
			newHeight = 0
		} else if width == "" && height != "" {
			newWidth = 0
			newHeight = parseInt(height)
		} else {
			newWidth = parseInt(width)
			newHeight = parseInt(height)
		}

		// Perform resizing
		newImage := imaging.Resize(img, newWidth, newHeight, imaging.CatmullRom)

		// Encode the image to the desired format
		var newFormat imaging.Format
		if format != "" {
			newFormat, err = imaging.FormatFromExtension("." + format)
			if err != nil {
				http.Error(w, fmt.Sprintf("Unsupported image format: %v", err), http.StatusBadRequest)
				return
			}
		} else {
			newFormat, err = imaging.FormatFromFilename(objectName)
			if err != nil {
				newFormat = imaging.JPEG
			}
		}

		// Prepare image for response
		var buf bytes.Buffer
		if quality != "" && newFormat == imaging.JPEG {
			err = imaging.Encode(&buf, newImage, imaging.JPEG, imaging.JPEGQuality(parseInt(quality)))
			if err != nil {
				http.Error(w, fmt.Sprintf("Image encoding failed: %v", err), http.StatusInternalServerError)
				return
			}
		} else {
			err = imaging.Encode(&buf, newImage, newFormat)
			if err != nil {
				http.Error(w, fmt.Sprintf("Image encoding failed: %v", err), http.StatusInternalServerError)
				return
			}
		}

		// Set Content-Type header
		contentLength := int64(buf.Len())
		w.Header().Set("Content-Length", fmt.Sprintf("%d", contentLength))

		// Set ETag header
		etag := fmt.Sprintf(`"%x"`, sha1.Sum(buf.Bytes()))
		w.Header().Set("ETag", etag)

		// Set Last-Modified header
		lastModified := time.Now().UTC().Format(http.TimeFormat)
		w.Header().Set("Last-Modified", lastModified)

		// Write the image to the response
		_, err = w.Write(buf.Bytes())
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to write image to response: %v", err), http.StatusInternalServerError)
			return
		}
	})

	// Start the server
	port := ":8080"
	fmt.Printf("Server running on %s\n", port)
	log.Fatal(http.ListenAndServe(port, nil))
}

// parseInt converts a string to an integer, returning 0 if conversion fails.
func parseInt(text string) int {
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}

	return value
}

// loadConfig loads S3 configuration from a YAML file.
func loadConfig(filename string) (*S3Config, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var config S3Config
	decoder := yaml.NewDecoder(file)
	if err := decoder.Decode(&config); err != nil {
		return nil, err
	}

	return &config, nil
}
