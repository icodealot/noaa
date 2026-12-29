// Package noaa implements a basic wrapper around api.weather.gov to
// grab HTTP responses to endpoints (i.e.: weather & forecast data)
// by the National Weather Service, an agency of the United States.
package noaa

import (
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// Cache used for point lookup to save some HTTP round trips
// key is expected to be PointsResponse.ID
var pointsCache = map[string]*PointsResponse{}

// Points returns a reference to a PointsResponse (cached if appropriate)
// which contains useful noaa endpoints for a given <lat,lon> to use in
// subsequent calls to the api
func Points(lat string, lon string) (points *PointsResponse, err error) {
	endpoint := config.endpointPoints(lat, lon)
	if pointsCache[endpoint] != nil {
		return pointsCache[endpoint], nil
	}
	err = decode(endpoint, &points)
	if err != nil {
		return nil, err
	}
	pointsCache[endpoint] = points
	return
}

// Office returns a reference to a OfficeResponse which contains details
// for a specific forecast office identified by ID
// For example, https://api.weather.gov/offices/LOT (Chicago)
func Office(id string) (office *OfficeResponse, err error) {
	err = decode(config.endpointOffices(id), &office)
	if err != nil {
		return nil, err
	}
	return
}

// Stations returns an array of observation station IDs (urls)
func Stations(lat string, lon string) (stations *StationsResponse, err error) {
	point, err := Points(lat, lon)
	if err != nil {
		return nil, err
	}
	err = decode(point.EndpointObservationStations, &stations)
	if err != nil {
		return nil, err
	}
	return
}

// ObservationsOption sets an optional query parameter for Observations.
// See: WithLimit, WithStart and WithEnd.
type ObservationsOption func(params url.Values)

// WithLimit sets the maximum number of observations to return. The newest
// observations are kept. The api returns an error unless limit is 1 to 500.
func WithLimit(limit int) ObservationsOption {
	return func(params url.Values) {
		params.Set("limit", strconv.Itoa(limit))
	}
}

// WithStart excludes observations recorded before start.
func WithStart(start time.Time) ObservationsOption {
	return func(params url.Values) {
		params.Set("start", start.UTC().Format(time.RFC3339))
	}
}

// WithEnd excludes observations recorded at or after end. The api returns an
// empty list, not an error, if end is before the start set using WithStart.
func WithEnd(end time.Time) ObservationsOption {
	return func(params url.Values) {
		params.Set("end", end.UTC().Format(time.RFC3339))
	}
}

// Returns the query string for the given options or "" if there are none.
func getObservationsQueryParams(options []ObservationsOption) string {
	params := url.Values{}
	for _, option := range options {
		option(params)
	}
	if len(params) == 0 {
		return ""
	}
	return "?" + params.Encode()
}

// Observations returns the most recent observations recorded by a single
// observation station identified by ID, newest first (500 max). Stations
// returns station URLs, and the station ID is the last segment of the URL.
// For example, the ID for https://api.weather.gov/stations/KMDW is KMDW.
// An unknown station ID may return an empty list instead of an error.
// Results can optionally be narrowed using WithLimit, WithStart and WithEnd.
// Observation values are always reported in SI units by the api, regardless
// of SetUnits. See: QuantitativeValue.UnitCode.
// For example, https://api.weather.gov/stations/KMDW/observations (Chicago)
func Observations(stationID string, options ...ObservationsOption) (observations *ObservationsResponse, err error) {
	err = decode(config.endpointObservations(stationID)+getObservationsQueryParams(options), &observations)
	if err != nil {
		return nil, err
	}
	return
}

// LatestObservation returns the latest observation recorded by a single
// observation station identified by ID. An unknown station ID returns an
// error. See: Observations.
// For example, https://api.weather.gov/stations/KMDW/observations/latest (Chicago)
func LatestObservation(stationID string) (observation *ObservationResponse, err error) {
	err = decode(config.endpointLatestObservation(stationID), &observation)
	if err != nil {
		return nil, err
	}
	return
}

// Forecast returns an array of forecast observations (14 periods and 2/day max)
func Forecast(lat string, lon string) (forecast *ForecastResponse, err error) {
	point, err := Points(lat, lon)
	if err != nil {
		return nil, err
	}
	err = decode(point.EndpointForecast+config.getUnitsQueryParam("?"), &forecast)
	if err != nil {
		return nil, err
	}
	forecast.Point = point
	updateForecastPeriods(forecast.Periods)
	return
}

// GridpointForecast returns an array of raw forecast data
func GridpointForecast(lat string, long string) (forecast *GridpointForecastResponse, err error) {
	point, err := Points(lat, long)
	if err != nil {
		return nil, err
	}
	err = decode(point.EndpointForecastGridData+config.getUnitsQueryParam("?"), &forecast)
	if err != nil {
		return nil, err
	}
	forecast.Point = point
	return forecast, nil
}

// HourlyForecast returns an array of raw hourly forecast data
func HourlyForecast(lat string, long string) (forecast *HourlyForecastResponse, err error) {
	point, err := Points(lat, long)
	if err != nil {
		return nil, err
	}
	err = decode(point.EndpointForecastHourly+config.getUnitsQueryParam("?"), &forecast)
	if err != nil {
		return nil, err
	}
	forecast.Point = point
	updateForecastPeriods(forecast.Periods)
	return forecast, nil
}

// Using the quantitative value feature flags to enable QV responses
// causes the noaa api to ignore the requested unit types. This also
// populates fields that were previously populated for backward
// compatibility. This is necessary because quantitative values replace
// deprecated fields with a nested object. See: QuantitativeValue.
// These are nice to have but may be deprecated in the future.
func updateForecastPeriods(periods []ForecastResponsePeriod) {
	for i, period := range periods {
		updateTemperature(&period)
		updateWindSpeed(&period)
		periods[i] = period
	}
}

// See: updateForecastPeriods
func updateTemperature(period *ForecastResponsePeriod) {
	wmoUnitCode := period.QuantitativeTemperature.UnitCode
	period.Temperature = period.QuantitativeTemperature.Value
	if config.Units == "si" {
		period.TemperatureUnit = "C"
		if wmoUnitCode != "wmoUnit:degC" {
			// assume its degrees F so convert it accordingly
			period.Temperature = (5.0 / 9.0) * (period.Temperature - 32)
		}
	} else {
		period.TemperatureUnit = "F"
		if wmoUnitCode == "wmoUnit:degC" {
			period.Temperature = ((9.0 / 5.0) * period.Temperature) + 32
		}
	}
}

const (
	KilometersPerMile = 1.60934
	MilesPerKilometer = 0.62137
)

// See: updateForecastPeriods
func updateWindSpeed(period *ForecastResponsePeriod) {
	wmoUnitCode := period.QuantitativeWindSpeed.UnitCode
	min := period.QuantitativeWindSpeed.MinValue
	max := period.QuantitativeWindSpeed.MaxValue
	value := period.QuantitativeWindSpeed.Value
	units := ""

	if config.Units == "si" {
		units = "km/h"
		if wmoUnitCode != "wmoUnit:km_h-1" {
			// assume its mph so convert it accordingly
			min *= KilometersPerMile
			max *= KilometersPerMile
			value *= KilometersPerMile
		}
	} else {
		units = "mph"
		if wmoUnitCode == "wmoUnit:km_h-1" {
			// assume its kmh so convert it accordingly
			min *= MilesPerKilometer
			max *= MilesPerKilometer
			value *= MilesPerKilometer
		}
	}

	// replicates legacy api behavior but using quantitative values
	if min == 0.0 && max == 0.0 {
		period.WindSpeed = fmt.Sprintf("%.0f %s", value, units)
	} else {
		period.WindSpeed = fmt.Sprintf("%.0f to %.0f %s", min, max, units)
	}
}
