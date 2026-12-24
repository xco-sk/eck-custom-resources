package elasticsearch

import (
	"strings"

	"github.com/elastic/go-elasticsearch/v9"
	"github.com/xco-sk/eck-custom-resources/apis/es.eck/v1alpha1"
	"github.com/xco-sk/eck-custom-resources/utils"
	ctrl "sigs.k8s.io/controller-runtime"
)

func DeleteComponentTemplate(esClient *elasticsearch.Client, componentTemplateName string) (ctrl.Result, error) {
	res, err := esClient.Cluster.DeleteComponentTemplate([]string{componentTemplateName})
	if err != nil || res.IsError() {
		return HandleDeleteResponse(err, res)
	}
	return ctrl.Result{}, nil
}

func GetComponentTemplateName(componentTemplate *v1alpha1.ComponentTemplate) string {
	if componentTemplate.Spec.ComponentTemplateName != "" {
		return componentTemplate.Spec.ComponentTemplateName
	}

	return componentTemplate.Name
}

func UpsertComponentTemplate(esClient *elasticsearch.Client, componentTemplate *v1alpha1.ComponentTemplate) (ctrl.Result, error) {
	componentTemplateName := GetComponentTemplateName(componentTemplate)

	res, err := esClient.Cluster.PutComponentTemplate(componentTemplateName, strings.NewReader(componentTemplate.Spec.Body))
	if err != nil || res.IsError() {
		return utils.GetRequeueResult(), GetClientErrorOrResponseError(err, res)
	}

	return ctrl.Result{}, nil
}

func ComponentTemplateExists(esClient *elasticsearch.Client, indexTemplateName string) (bool, error) {

	res, err := esClient.Cluster.ExistsComponentTemplate([]string{indexTemplateName})
	if err != nil {
		return false, err
	}
	if res.StatusCode <= 299 {
		return true, nil
	}
	if res.StatusCode == 404 {
		return false, nil
	}

	return false, GetClientErrorOrResponseError(nil, res)
}
