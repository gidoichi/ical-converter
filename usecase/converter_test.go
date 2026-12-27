package usecase_test

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
	"testing"

	ical "github.com/arran4/golang-ical"
	eerror "github.com/gidoichi/ical-converter/entity/error"
	"github.com/gidoichi/ical-converter/usecase"
	"github.com/gidoichi/ical-converter/usecase/mock_usecase"
	"go.uber.org/mock/gomock"
)

type stringICalDataSource struct {
	data string
}

func (d stringICalDataSource) GetICal() (*ical.Calendar, error) {
	return ical.ParseCalendar(strings.NewReader(d.data))
}

type simpleRepository struct {
}

func (r *simpleRepository) GetICal(source usecase.DataSource) (*ical.Calendar, error) {
	return source.GetICal()
}

func Example() {
	source := stringICalDataSource{
		data: `
BEGIN:VCALENDAR
PRODID:-//xyz Corp//NONSGML PDA Calendar Version 1.0//EN
VERSION:2.0
BEGIN:VTODO
DTSTAMP:19960704T120000Z
UID:uid1@example.com
DTSTART:19960918T143000Z
DUE:19960920T220000Z
SUMMARY:Networld+Interop Conference
END:VTODO
END:VCALENDAR`,
	}

	repo := simpleRepository{}
	converter := usecase.NewConverter(&repo)
	cal, err := converter.Convert(source)
	if err != nil {
		log.Fatal(err)
	}

	// Serialized calendar has CRLF. To remove CR for this example, strings.Replace is used.
	fmt.Println(strings.Replace(cal.Serialize(), "\r", "", -1))
	// Output:
	// BEGIN:VCALENDAR
	// PRODID:-//xyz Corp//NONSGML PDA Calendar Version 1.0//EN
	// VERSION:2.0
	// BEGIN:VEVENT
	// UID:uid1@example.com
	// DTSTAMP:19960704T120000Z
	// DTSTART:19960918T143000Z
	// DTEND:19960920T220000Z
	// SUMMARY:Networld+Interop Conference
	// END:VEVENT
	// END:VCALENDAR
}

func TestConverterCanConvertVtodoToVevent(t *testing.T) {
	// Given

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	repository := mock_usecase.NewMockRepository(ctrl)
	given := ical.Calendar{
		Components: []ical.Component{
			&ical.VTodo{
				ComponentBase: ical.ComponentBase{
					Properties: []ical.IANAProperty{
						{BaseProperty: ical.BaseProperty{IANAToken: "UID", Value: "1"}},
						{BaseProperty: ical.BaseProperty{IANAToken: "SUMMARY", Value: "test"}},
						{BaseProperty: ical.BaseProperty{IANAToken: "COMPLETED", Value: "20070707T100000Z"}},
						{BaseProperty: ical.BaseProperty{IANAToken: "STATUS", Value: "COMPLETED"}},
						{BaseProperty: ical.BaseProperty{IANAToken: "DUE", Value: "20070707T100000Z"}},
					},
				},
			},
		},
	}
	dataSource := mock_usecase.NewMockDataSource(ctrl)
	repository.EXPECT().GetICal(dataSource).Return(&given, nil)
	converter := usecase.NewConverter(repository)

	// When

	cal, err := converter.Convert(dataSource)

	// Then

	if err != nil {
		t.Errorf("unexpected error: %s", err)
	}
	if len(cal.Components) != 1 {
		t.Errorf("unexpected calendar: %s", cal.Serialize())
	}
	if _, ok := cal.Components[0].(*ical.VEvent); !ok {
		t.Errorf("unexpected component type: %s", reflect.TypeOf(cal.Components[0]))
	}

	if len(cal.Components[0].UnknownPropertiesIANAProperties()) != 4 {
		t.Errorf("unexpected properties: %s", cal.Serialize())
	}
	for _, comp := range cal.Components[0].UnknownPropertiesIANAProperties() {
		switch comp.IANAToken {
		case "UID":
			if comp.Value != "1" {
				t.Errorf("unexpected UID: %s", comp.Value)
			}
		case "SUMMARY":
			if comp.Value != "test" {
				t.Errorf("unexpected SUMMARY: %s", comp.Value)
			}
		case "STATUS":
			if comp.Value != "CANCELLED" {
				t.Errorf("unexpected STATUS: %s", comp.Value)
			}
		case "DTEND":
			if comp.Value != "20070707T100000Z" {
				t.Errorf("unexpected DTEND: %s", comp.Value)
			}
		default:
			t.Errorf("unexpected property: %s", comp.IANAToken)
		}
	}
}

func TestConverterPreservesRepeatedProperties(t *testing.T) {
	properties := []string{
		"EXDATE:20261202T100000Z",
		"EXDATE:20261204T100000Z",
		"ATTENDEE;CN=Alex:mailto:alex@example.com",
		"ATTENDEE;CN=Sam:mailto:sam@example.com",
	}
	source := stringICalDataSource{data: `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//Example//Calendar//EN
BEGIN:VTODO
UID:recurring@example.com
DTSTAMP:20261101T100000Z
DTSTART:20261201T100000Z
RRULE:FREQ=DAILY;COUNT=5
` + strings.Join(properties, "\n") + `
END:VTODO
END:VCALENDAR`}
	converter := usecase.NewConverter(&simpleRepository{})

	cal, err := converter.Convert(source)
	if err != nil {
		t.Fatal(err)
	}

	output := cal.Serialize(ical.WithNewLineUnix)
	for _, property := range properties {
		if strings.Count(output, property+"\n") != 1 {
			t.Errorf("expected %q once in converted calendar: %s", property, output)
		}
	}
}

func TestConverterDropsVtimezone(t *testing.T) {
	// Given

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	repository := mock_usecase.NewMockRepository(ctrl)
	given := ical.Calendar{
		Components: []ical.Component{
			&ical.VTimezone{
				ComponentBase: ical.ComponentBase{
					Properties: []ical.IANAProperty{
						{BaseProperty: ical.BaseProperty{IANAToken: "TZID", Value: "America/New_York"}},
					},
				},
			},
		},
	}
	dataSource := mock_usecase.NewMockDataSource(ctrl)
	repository.EXPECT().GetICal(dataSource).Return(&given, nil)
	converter := usecase.NewConverter(repository)

	// When

	cal, err := converter.Convert(dataSource)

	// Then

	if err != nil {
		t.Errorf("unexpected error: %s", err)
	}
	if len(cal.Components) != 0 {
		t.Errorf("unexpected calendar: %s", cal.Serialize())
	}
}

func TestConverterConvertsSuccessfullyWhenSomeComponentsHaveErrors(t *testing.T) {
	// Given
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	repository := mock_usecase.NewMockRepository(ctrl)
	given := ical.Calendar{
		Components: []ical.Component{},
	}
	dataSource := mock_usecase.NewMockDataSource(ctrl)
	repository.EXPECT().GetICal(dataSource).Return(&given, eerror.NewComponentsError(errors.New("error")))
	converter := usecase.NewConverter(repository)

	// When
	_, err := converter.Convert(dataSource)

	// Then
	if err != nil {
		t.Errorf("unexpected error: %s", err)
	}
}

func TestConverterCallingConvertReturnsErrorWithUnknownComponents(t *testing.T) {
	// Given
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	repository := mock_usecase.NewMockRepository(ctrl)
	given := ical.Calendar{
		Components: []ical.Component{
			&ical.VJournal{},
		},
	}
	dataSource := mock_usecase.NewMockDataSource(ctrl)
	repository.EXPECT().GetICal(dataSource).Return(&given, nil)
	converter := usecase.NewConverter(repository)

	// When
	_, err := converter.Convert(dataSource)

	// Then
	if err == nil {
		t.Error("expected error, but not")
	}
}
