package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

const (
	FILE   = "./weight.csv"
	HEADER = "Body\nweight,bmi,fat,date,time\n"
)

type csvEntry struct {
	Weight   float32
	BMI      float32
	Fat      float32
	DateTime time.Time
}

type CSV struct {
	entries map[int]csvEntry
}

func main() {
	csv := CSV{
		entries: map[int]csvEntry{},
	}
	var weight, bmi, fat float32
	addMore := "n"

	for {
		fmt.Print("Enter your weight: ")
		fmt.Scan(&weight)

		fmt.Print("Enter your BMI: ")
		fmt.Scan(&bmi)

		fmt.Print("Enter your body fat percentage: ")
		fmt.Scan(&fat)

		csv.AddEntry(weight, bmi, fat)

		fmt.Print("Add another? (y/N) ")
		fmt.Scan(&addMore)
		if strings.ToLower(addMore) != "y" {
			break
		}
	}

	csv.PrintEntries()
	csv.SaveEntries()

	csv.Upload()
}

func (c CSV) AddEntry(weight, bmi, fat float32) error {
	const Layout = "2006 Jan 02 15:04:05"
	scanner := bufio.NewScanner(os.Stdin)
	length := len(c.entries)
	timeToUse := time.Now()

	fmt.Printf("Is the correct date/time %s? (Y/n) ", timeToUse.Format(Layout))
	scanner.Scan()
	err := scanner.Err()
	if err != nil {
		return fmt.Errorf("unable to read input: %w", err)
	}
	update := scanner.Text()

	if strings.ToLower(update) == "n" {
		fmt.Printf("Enter the correct time/date in format `%s`: ", Layout)

		scanner.Scan()
		err := scanner.Err()
		if err != nil {
			return fmt.Errorf("unable to read input: %w", err)
		}
		update := scanner.Text()

		updatedTime, err := time.Parse(Layout, update)
		if err != nil {
			return fmt.Errorf("could not parse time: %w", err)
		}

		timeToUse = updatedTime
	}

	c.entries[length] = csvEntry{
		weight,
		bmi,
		fat,
		timeToUse,
	}

	return nil
}

func (c CSV) GetEntries() []string {
	lines := make([]string, len(c.entries))

	for i, e := range c.entries {
		date := e.DateTime.Format("2006-01-02")
		time := e.DateTime.Format("15:04:05")
		lines[i] = fmt.Sprintf("%0.2f,%0.2f,%0.2f,%s,%s", e.Weight, e.BMI, e.Fat, date, time)
	}

	return lines
}

func (c CSV) PrintEntries() {
	lines := c.GetEntries()

	for _, line := range lines {
		fmt.Println(line)
	}
}

func (c CSV) SaveEntries() error {
	lines := c.GetEntries()

	f, err := os.Create(FILE)
	if err != nil {
		return err
	}
	defer f.Close()

	f.WriteString(HEADER)

	for _, line := range lines {
		_, err := f.WriteString(line + "\n")
		if err != nil {
			return err
		}
	}

	f.Sync()

	return nil
}

func GetAuthCookie() (string, error) {
	fmt.Println("Starting Chrome browser...")

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Start with headless disabled so user can interact
	opts := append(
		chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", false),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
	)

	allocCtx, cancel2 := chromedp.NewExecAllocator(ctx, opts...)
	defer cancel2()

	ctx, cancel3 := chromedp.NewContext(allocCtx)
	defer cancel3()

	fmt.Println("Navigating to Garmin Connect login page...")
	// Open login page and wait for user to log in
	err := chromedp.Run(
		ctx,
		chromedp.Navigate("https://connect.garmin.com/signin/"),
		chromedp.WaitVisible(`#username`, chromedp.ByID), // Wait for login form
	)
	if err != nil {
		return "", err
	}

	fmt.Println("Please log in to Garmin Connect in the opened browser window.")
	fmt.Println("After logging in and being redirected to the dashboard, press Enter here to continue...")
	fmt.Scanln() // Wait for user confirmation

	// Navigate to import page
	err = chromedp.Run(
		ctx,
		chromedp.Navigate("https://connect.garmin.com/modern/import-data"),
		chromedp.Sleep(2*time.Second), // Wait for page to load
	)
	if err != nil {
		return "", err
	}

	// Get cookies
	var cookies []*network.Cookie
	err = chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		cookies, err = network.GetCookies().Do(ctx)
		return err
	}))
	if err != nil {
		return "", err
	}

	// Find the relevant auth cookie - try common Garmin cookie names
	for _, cookie := range cookies {
		if cookie.Name == "SESSIONID" || cookie.Name == "JWT_FGP" || cookie.Name == "GARMIN-SSO" {
			return cookie.Value, nil
		}
	}

	return "", fmt.Errorf("auth cookie not found")
}

func (c CSV) Upload() error {
	fileContents, err := os.ReadFile("./weight.csv")
	if err != nil {
		return fmt.Errorf("unable to open file: %w", err)
	}

	body := fmt.Sprintf(`
------geckoformboundary643ca87de965ebe130d15e91616440a2
Content-Disposition: form-data; name="userfile"; filename="weight.csv"
Content-Type: text/csv

%s

------geckoformboundary643ca87de965ebe130d15e91616440a2--
	`, string(fileContents))

	req, err := http.NewRequest("POST", "https://connect.garmin.com/gc-api/upload-service/upload/fitbit/csv", strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("network error: %w", err)
	}

	cookieValue, err := GetAuthCookie()
	if err != nil {
		return fmt.Errorf("unable to get auth cookie: %w", err)
	}

	cookie := http.Cookie{
		Name:  "SESSIONID", // Use the actual cookie name
		Value: cookieValue,
	}
	req.AddCookie(&cookie)

	client := http.Client{}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("bad response: %w", err)
	}
	defer res.Body.Close()

	fmt.Print(res.Body)

	return nil
}
